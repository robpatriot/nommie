package api

import (
	"context"

	"connectrpc.com/connect"

	"github.com/robpatriot/nommie/internal/auth"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
)

// userService answers the calls about the person making them.
type userService struct{}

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
