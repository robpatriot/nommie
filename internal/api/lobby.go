package api

import (
	"context"

	"connectrpc.com/connect"

	"github.com/robpatriot/nommie/internal/engine"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/lobbystream"
)

// lobbyService answers what the lobby page shows.
type lobbyService struct {
	hub *lobbystream.Hub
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
		}},
	}))
}

func (s lobbySink) Heartbeat(token string) error {
	return sendError(s.stream.Send(&nommiev1.WatchLobbyResponse{
		Message: &nommiev1.WatchLobbyResponse_Heartbeat{Heartbeat: &nommiev1.LobbyHeartbeat{Token: token}},
	}))
}

func entriesToWire(entries []lobbystream.Entry) []*nommiev1.LobbyGame {
	games := make([]*nommiev1.LobbyGame, len(entries))
	for i, entry := range entries {
		game := entry.Game
		seats := make([]*nommiev1.Occupant, len(game.Seats))
		for seat, occupant := range game.Seats {
			seats[seat] = occupantToWire(occupant, game.Names)
		}
		games[i] = &nommiev1.LobbyGame{
			GameId:     int64(game.ID),
			Name:       game.Name,
			Started:    game.Started,
			HostUserId: int64(game.Host),
			Seats:      seats,
		}
		// Only a game to join says how; elsewhere the option is left
		// unspecified, as the definition promises.
		if entry.Join != engine.JoinNotOffered {
			games[i].Join = joinOptionToWire(entry.Join)
		}
	}
	return games
}
