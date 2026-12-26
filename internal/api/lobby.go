package api

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/robpatriot/nommie/internal/apierror"
	"github.com/robpatriot/nommie/internal/engine"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/lobbystream"
	"github.com/robpatriot/nommie/internal/storage"
)

// lobbyService answers what the lobby page shows.
type lobbyService struct {
	hub   *lobbystream.Hub
	games Games
}

// maxFinishedPage is the most finished games one call returns. The lobby
// asks for five and the history page for a screen or two.
const maxFinishedPage = 50

func (l lobbyService) ListFinishedGames(ctx context.Context, req *connect.Request[nommiev1.ListFinishedGamesRequest]) (*connect.Response[nommiev1.ListFinishedGamesResponse], error) {
	player, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	size := int(req.Msg.GetPageSize())
	if size < 1 || size > maxFinishedPage {
		return nil, apierror.New(nommiev1.ErrorCode_ERROR_CODE_VALIDATION_ERROR, FieldParam, "page_size")
	}
	var after *storage.FinishedAfter
	if token := req.Msg.GetPageToken(); token != "" {
		mark, err := decodePageToken(token)
		if err != nil {
			return nil, apierror.Wrap(err, nommiev1.ErrorCode_ERROR_CODE_INVALID_CURSOR)
		}
		after = &mark
	}
	// One game more than the page shows says whether another page follows.
	games, err := l.games.FinishedGames(ctx, player, after, size+1)
	if err != nil {
		return nil, err
	}
	res := &nommiev1.ListFinishedGamesResponse{}
	if len(games) > size {
		games = games[:size]
		last := games[size-1]
		res.NextPageToken = encodePageToken(storage.FinishedAfter{Ended: last.Ended, ID: last.ID})
	}
	res.Games = make([]*nommiev1.FinishedGame, len(games))
	for i, game := range games {
		seats := make([]*nommiev1.FinishedSeat, len(game.Seats))
		for seat, occupant := range game.Seats {
			seats[seat] = &nommiev1.FinishedSeat{
				Occupant: listedOccupantToWire(occupant, game.Names),
				Score:    int32(game.Scores[seat]),
				Won:      game.Won[seat],
			}
		}
		res.Games[i] = &nommiev1.FinishedGame{
			GameId:  int64(game.ID),
			Name:    game.Name,
			EndedAt: timestamppb.New(game.Ended),
			Seats:   seats,
		}
	}
	return connect.NewResponse(res), nil
}

// A page token holds the end and the id of the last game of a page, in
// sixteen bytes: the end in microseconds since the Unix epoch, which is all
// the precision the database keeps, then the id. The caller is never told
// what it holds, so it can change without the API changing. Nothing guards
// it against a caller who makes their own: at worst they skip part of their
// own list. The next page continues strictly after it: with page numbers, a
// game that finished meanwhile would move the rest down and show one twice.
const pageTokenBytes = 16

func encodePageToken(after storage.FinishedAfter) string {
	b := make([]byte, 0, pageTokenBytes)
	b = binary.BigEndian.AppendUint64(b, uint64(after.Ended.UnixMicro()))
	b = binary.BigEndian.AppendUint64(b, uint64(after.ID))
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodePageToken(token string) (storage.FinishedAfter, error) {
	b, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return storage.FinishedAfter{}, fmt.Errorf("decoding a page token: %w", err)
	}
	if len(b) != pageTokenBytes {
		return storage.FinishedAfter{}, fmt.Errorf("a page token of %d bytes, want %d", len(b), pageTokenBytes)
	}
	ended := int64(binary.BigEndian.Uint64(b[:8]))
	id := int64(binary.BigEndian.Uint64(b[8:]))
	if id < 1 {
		return storage.FinishedAfter{}, fmt.Errorf("a page token with game id %d", id)
	}
	// Every game ends after the epoch. An end before it may be one the
	// database cannot hold, which would fail the query as a fault.
	if ended < 0 {
		return storage.FinishedAfter{}, fmt.Errorf("a page token with end %d", ended)
	}
	return storage.FinishedAfter{Ended: time.UnixMicro(ended).UTC(), ID: storage.GameID(id)}, nil
}

func (l lobbyService) WatchLobby(ctx context.Context, req *connect.Request[nommiev1.WatchLobbyRequest], stream *connect.ServerStream[nommiev1.WatchLobbyResponse]) error {
	player, err := caller(ctx)
	if err != nil {
		return err
	}
	return streamError(l.hub.Stream(ctx, player, req.Msg.GetLastToken(), lobbySink{stream: stream}))
}

// A lobbySink sends what a stream of the lobby says as the API's messages.
type lobbySink struct {
	stream *connect.ServerStream[nommiev1.WatchLobbyResponse]
}

func (s lobbySink) Lists(lists lobbystream.Lists, token string) error {
	return sendError(s.stream.Send(&nommiev1.WatchLobbyResponse{
		Message: &nommiev1.WatchLobbyResponse_Lists{Lists: &nommiev1.LobbyLists{
			MyGames:      entriesToWire(lists.Mine),
			GamesToJoin:  entriesToWire(lists.ToJoin),
			GamesToWatch: entriesToWire(lists.ToWatch),
			Token:        token,

			GamesToJoinTotal:  int32(lists.ToJoinTotal),
			GamesToWatchTotal: int32(lists.ToWatchTotal),
			FreeSeatsTotal:    int32(lists.FreeSeatsTotal),
		}},
	}))
}

func (s lobbySink) Heartbeat(token string) error {
	return sendError(s.stream.Send(&nommiev1.WatchLobbyResponse{
		Message: &nommiev1.WatchLobbyResponse_Heartbeat{Heartbeat: &nommiev1.LobbyHeartbeat{Token: token}},
	}))
}

// listedOccupantToWire is occupantToWire for the lobby's lists and the
// finished games: they read no AI version, so they send none rather than a
// version of 0.0.
func listedOccupantToWire(occupant engine.Occupant, names map[engine.PlayerID]string) *nommiev1.Occupant {
	wire := occupantToWire(occupant, names)
	if ai := wire.GetAi(); ai != nil {
		ai.Version = nil
	}
	return wire
}

func entriesToWire(entries []lobbystream.Entry) []*nommiev1.LobbyGame {
	games := make([]*nommiev1.LobbyGame, len(entries))
	for i, entry := range entries {
		game := entry.Game
		seats := make([]*nommiev1.Occupant, len(game.Seats))
		for seat, occupant := range game.Seats {
			seats[seat] = listedOccupantToWire(occupant, game.Names)
		}
		games[i] = &nommiev1.LobbyGame{
			GameId:     int64(game.ID),
			Name:       game.Name,
			Started:    game.Started,
			Locked:     game.Locked,
			HostUserId: int64(game.Host),
			Seats:      seats,
			CreatedAt:  timestamppb.New(game.Created),
		}
		// Only a game to join says how; elsewhere the option is left
		// unspecified, as the definition promises.
		if entry.Join != engine.JoinNotOffered {
			games[i].Join = joinOptionToWire(entry.Join)
		}
	}
	return games
}
