package api

import (
	"context"

	"connectrpc.com/connect"

	"github.com/robpatriot/nommie/internal/auth"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/userstream"
)

// userService answers the calls about the person making them.
type userService struct {
	streams *userstream.Streams
}

func (userService) GetMe(ctx context.Context, _ *connect.Request[nommiev1.GetMeRequest]) (*connect.Response[nommiev1.GetMeResponse], error) {
	user, err := auth.UserFrom(ctx)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&nommiev1.GetMeResponse{User: &nommiev1.User{
		Id:          int64(user.ID),
		DisplayName: user.DisplayName,
		Admin:       user.Admin,
	}}), nil
}

func (u userService) WatchUser(ctx context.Context, req *connect.Request[nommiev1.WatchUserRequest], stream *connect.ServerStream[nommiev1.WatchUserResponse]) error {
	player, err := caller(ctx)
	if err != nil {
		return err
	}
	return streamError(u.streams.Run(ctx, player, req.Msg.GetLastToken(), userSink{stream: stream}))
}

// A userSink sends what a stream of waiting games says as the API's
// messages.
type userSink struct {
	stream *connect.ServerStream[nommiev1.WatchUserResponse]
}

func (s userSink) Waiting(games []storage.GameID, token string) error {
	ids := make([]int64, len(games))
	for i, game := range games {
		ids[i] = int64(game)
	}
	return sendError(s.stream.Send(&nommiev1.WatchUserResponse{
		Message: &nommiev1.WatchUserResponse_WaitingGames{
			WaitingGames: &nommiev1.WaitingGames{GameIds: ids, Token: token},
		},
	}))
}

func (s userSink) Heartbeat(token string) error {
	return sendError(s.stream.Send(&nommiev1.WatchUserResponse{
		Message: &nommiev1.WatchUserResponse_Heartbeat{Heartbeat: &nommiev1.UserHeartbeat{Token: token}},
	}))
}
