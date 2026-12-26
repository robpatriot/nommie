package api

import (
	"context"
	"log/slog"
	"time"

	"connectrpc.com/connect"

	"github.com/robpatriot/nommie/internal/apierror"
	"github.com/robpatriot/nommie/internal/auth"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/gameservice"
	"github.com/robpatriot/nommie/internal/gamestream"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/storage"
)

// gameService answers the calls that act on a game. Each one says which
// action of the engine the call is and leaves the rest to the game service:
// no rule and no access check is written here.
type gameService struct {
	games    Games
	notifier Notifier
	aiTurns  AITurns
	streams  *gamestream.Streams
	log      *slog.Logger
}

// announce tells every server that the game changed, so that each wakes the
// streams watching it, those of the people whose waiting games it may have
// changed, and its lobby if the lists may have changed. The change has
// committed, so a failure here fails nothing: a stream learns of the change
// when it checks the game after ten seconds in which it sent nothing.
//
// It then has the move of an AI player made, if one is now due. That move
// is no part of the call: the call answers without waiting for it.
func (g gameService) announce(ctx context.Context, id storage.GameID, change gameservice.Change) {
	if change.AIDue {
		defer g.aiTurns.Play(ctx, id)
	}
	if len(change.Events) == 0 && !change.Deleted && !change.Lobby {
		return
	}
	// The change stands even if its caller has gone, so the news of it is
	// sent regardless, within a limit of its own.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), callTimeout)
	defer cancel()
	if err := g.notifier.GameChanged(ctx, id, change.Waited, change.Lobby); err != nil {
		g.log.WarnContext(ctx, "a game change was not announced", "game", int64(id), "error", err)
	}
}

// caller returns the player making the call.
func caller(ctx context.Context) (engine.PlayerID, error) {
	user, err := auth.UserFrom(ctx)
	return user.ID, err
}

// changeTable makes the caller's change to who is at a game's table.
func (g gameService) changeTable(ctx context.Context, gameID, version int64, action engine.TableAction) (gameservice.Change, error) {
	player, err := caller(ctx)
	if err != nil {
		return gameservice.Change{}, err
	}
	change, err := g.games.ChangeTable(ctx, storage.GameID(gameID), player, version, action, time.Now())
	if err != nil {
		return gameservice.Change{}, gameError(err)
	}
	g.announce(ctx, storage.GameID(gameID), change)
	return change, nil
}

// move makes the caller's move in the card game.
func (g gameService) move(ctx context.Context, gameID, version int64, action engine.Action) (gameservice.Change, error) {
	player, err := caller(ctx)
	if err != nil {
		return gameservice.Change{}, err
	}
	change, err := g.games.Move(ctx, storage.GameID(gameID), player, version, action, time.Now())
	if err != nil {
		return gameservice.Change{}, gameError(err)
	}
	g.announce(ctx, storage.GameID(gameID), change)
	return change, nil
}

func (g gameService) CreateGame(ctx context.Context, req *connect.Request[nommiev1.CreateGameRequest]) (*connect.Response[nommiev1.CreateGameResponse], error) {
	player, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	created, err := g.games.CreateGame(ctx, player, req.Msg.GetName(), req.Msg.GetLocked())
	if err != nil {
		return nil, gameError(err)
	}
	// Nobody can be watching a new game, but it is new to the lobby.
	g.announce(ctx, created.ID, gameservice.Change{Version: created.Version, Lobby: true})
	return connect.NewResponse(&nommiev1.CreateGameResponse{GameId: int64(created.ID), Version: created.Version}), nil
}

func (g gameService) GetGame(ctx context.Context, req *connect.Request[nommiev1.GetGameRequest]) (*connect.Response[nommiev1.GetGameResponse], error) {
	player, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	id := storage.GameID(req.Msg.GetGameId())
	viewed, err := g.games.View(ctx, id, player)
	if err != nil {
		return nil, gameError(err)
	}
	return connect.NewResponse(&nommiev1.GetGameResponse{Game: snapshot(id, viewed)}), nil
}

func (g gameService) EnterGame(ctx context.Context, req *connect.Request[nommiev1.EnterGameRequest]) (*connect.Response[nommiev1.EnterGameResponse], error) {
	player, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	if err := g.games.Enter(ctx, storage.GameID(req.Msg.GetGameId()), player, req.Msg.GetCode()); err != nil {
		return nil, gameError(err)
	}
	return connect.NewResponse(&nommiev1.EnterGameResponse{}), nil
}

func (g gameService) DeleteGame(ctx context.Context, req *connect.Request[nommiev1.DeleteGameRequest]) (*connect.Response[nommiev1.DeleteGameResponse], error) {
	player, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	id := storage.GameID(req.Msg.GetGameId())
	change, err := g.games.Delete(ctx, id, player, req.Msg.GetVersion(), time.Now())
	if err != nil {
		return nil, gameError(err)
	}
	g.announce(ctx, id, change)
	return connect.NewResponse(&nommiev1.DeleteGameResponse{}), nil
}

func (g gameService) RenameGame(ctx context.Context, req *connect.Request[nommiev1.RenameGameRequest]) (*connect.Response[nommiev1.RenameGameResponse], error) {
	player, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	id := storage.GameID(req.Msg.GetGameId())
	change, err := g.games.Rename(ctx, id, player, req.Msg.GetVersion(), req.Msg.GetName())
	if err != nil {
		return nil, gameError(err)
	}
	g.announce(ctx, id, change)
	return connect.NewResponse(&nommiev1.RenameGameResponse{Version: change.Version}), nil
}

func (g gameService) JoinGame(ctx context.Context, req *connect.Request[nommiev1.JoinGameRequest]) (*connect.Response[nommiev1.JoinGameResponse], error) {
	change, err := g.changeTable(ctx, req.Msg.GetGameId(), req.Msg.GetVersion(), engine.Join{})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&nommiev1.JoinGameResponse{Version: change.Version}), nil
}

func (g gameService) TakeAISeat(ctx context.Context, req *connect.Request[nommiev1.TakeAISeatRequest]) (*connect.Response[nommiev1.TakeAISeatResponse], error) {
	change, err := g.changeTable(ctx, req.Msg.GetGameId(), req.Msg.GetVersion(), engine.TakeAISeat{})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&nommiev1.TakeAISeatResponse{Version: change.Version}), nil
}

func (g gameService) LeaveGame(ctx context.Context, req *connect.Request[nommiev1.LeaveGameRequest]) (*connect.Response[nommiev1.LeaveGameResponse], error) {
	// The game service supplies the AI player that takes over the seat.
	change, err := g.changeTable(ctx, req.Msg.GetGameId(), req.Msg.GetVersion(), engine.Leave{})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&nommiev1.LeaveGameResponse{Version: change.Version, Deleted: change.Deleted}), nil
}

func (g gameService) TakeSeatBack(ctx context.Context, req *connect.Request[nommiev1.TakeSeatBackRequest]) (*connect.Response[nommiev1.TakeSeatBackResponse], error) {
	change, err := g.changeTable(ctx, req.Msg.GetGameId(), req.Msg.GetVersion(), engine.TakeSeatBack{})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&nommiev1.TakeSeatBackResponse{Version: change.Version}), nil
}

func (g gameService) SetReady(ctx context.Context, req *connect.Request[nommiev1.SetReadyRequest]) (*connect.Response[nommiev1.SetReadyResponse], error) {
	change, err := g.changeTable(ctx, req.Msg.GetGameId(), req.Msg.GetVersion(), engine.SetReady{Ready: req.Msg.GetReady()})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&nommiev1.SetReadyResponse{Version: change.Version}), nil
}

func (g gameService) AddAI(ctx context.Context, req *connect.Request[nommiev1.AddAIRequest]) (*connect.Response[nommiev1.AddAIResponse], error) {
	action := engine.AddAI{AI: aiFromWire(req.Msg.GetPersonality(), req.Msg.GetDifficulty())}
	change, err := g.changeTable(ctx, req.Msg.GetGameId(), req.Msg.GetVersion(), action)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&nommiev1.AddAIResponse{Version: change.Version}), nil
}

func (g gameService) RemoveAI(ctx context.Context, req *connect.Request[nommiev1.RemoveAIRequest]) (*connect.Response[nommiev1.RemoveAIResponse], error) {
	action := engine.RemoveAI{Seat: seatFromWire(req.Msg.GetSeat())}
	change, err := g.changeTable(ctx, req.Msg.GetGameId(), req.Msg.GetVersion(), action)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&nommiev1.RemoveAIResponse{Version: change.Version}), nil
}

func (g gameService) ChangeAI(ctx context.Context, req *connect.Request[nommiev1.ChangeAIRequest]) (*connect.Response[nommiev1.ChangeAIResponse], error) {
	action := engine.ChangeAI{
		Seat: seatFromWire(req.Msg.GetSeat()),
		AI:   aiFromWire(req.Msg.GetPersonality(), req.Msg.GetDifficulty()),
	}
	change, err := g.changeTable(ctx, req.Msg.GetGameId(), req.Msg.GetVersion(), action)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&nommiev1.ChangeAIResponse{Version: change.Version}), nil
}

func (g gameService) RemovePlayer(ctx context.Context, req *connect.Request[nommiev1.RemovePlayerRequest]) (*connect.Response[nommiev1.RemovePlayerResponse], error) {
	// No user has an id below 1, so such a request names nobody.
	if req.Msg.GetUserId() <= 0 {
		return nil, apierror.New(nommiev1.ErrorCode_ERROR_CODE_VALIDATION_ERROR, FieldParam, "user_id")
	}
	action := engine.RemovePlayer{Player: engine.PlayerID(req.Msg.GetUserId())}
	change, err := g.changeTable(ctx, req.Msg.GetGameId(), req.Msg.GetVersion(), action)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&nommiev1.RemovePlayerResponse{Version: change.Version}), nil
}

func (g gameService) StartGame(ctx context.Context, req *connect.Request[nommiev1.StartGameRequest]) (*connect.Response[nommiev1.StartGameResponse], error) {
	change, err := g.changeTable(ctx, req.Msg.GetGameId(), req.Msg.GetVersion(), engine.StartGame{})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&nommiev1.StartGameResponse{Version: change.Version}), nil
}

func (g gameService) ListAIPlayers(ctx context.Context, _ *connect.Request[nommiev1.ListAIPlayersRequest]) (*connect.Response[nommiev1.ListAIPlayersResponse], error) {
	if _, err := caller(ctx); err != nil {
		return nil, err
	}
	return connect.NewResponse(&nommiev1.ListAIPlayersResponse{OfferedAi: offeredToWire()}), nil
}

func (g gameService) Bid(ctx context.Context, req *connect.Request[nommiev1.BidRequest]) (*connect.Response[nommiev1.BidResponse], error) {
	// A bid of 0 is a real bid, so a request that holds none is refused and
	// not read as one.
	if req.Msg.Tricks == nil {
		return nil, apierror.New(nommiev1.ErrorCode_ERROR_CODE_VALIDATION_ERROR, FieldParam, "tricks")
	}
	change, err := g.move(ctx, req.Msg.GetGameId(), req.Msg.GetVersion(), engine.Bid{Tricks: int(req.Msg.GetTricks())})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&nommiev1.BidResponse{Version: change.Version}), nil
}

func (g gameService) ChooseTrump(ctx context.Context, req *connect.Request[nommiev1.ChooseTrumpRequest]) (*connect.Response[nommiev1.ChooseTrumpResponse], error) {
	action := engine.ChooseTrump{Trump: trumpFromWire(req.Msg.GetTrump())}
	change, err := g.move(ctx, req.Msg.GetGameId(), req.Msg.GetVersion(), action)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&nommiev1.ChooseTrumpResponse{Version: change.Version}), nil
}

func (g gameService) PlayCard(ctx context.Context, req *connect.Request[nommiev1.PlayCardRequest]) (*connect.Response[nommiev1.PlayCardResponse], error) {
	action := engine.PlayCard{Card: cardFromWire(req.Msg.GetCard())}
	change, err := g.move(ctx, req.Msg.GetGameId(), req.Msg.GetVersion(), action)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&nommiev1.PlayCardResponse{Version: change.Version}), nil
}
