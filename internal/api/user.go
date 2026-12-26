package api

import (
	"context"
	"errors"
	"log/slog"

	"connectrpc.com/connect"

	"github.com/robpatriot/nommie/internal/account"
	"github.com/robpatriot/nommie/internal/apierror"
	"github.com/robpatriot/nommie/internal/engine"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/nametext"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/userstream"
)

// errNoSetting: a SetSetting request names no setting to change.
var errNoSetting = errors.New("the request names no setting")

// userService answers the calls about the person making them.
type userService struct {
	accounts *account.Service
	notifier Notifier
	streams  *userstream.Streams
	log      *slog.Logger
}

func (u userService) GetMe(ctx context.Context, _ *connect.Request[nommiev1.GetMeRequest]) (*connect.Response[nommiev1.GetMeResponse], error) {
	player, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	acc, err := u.accounts.Get(ctx, player)
	if err != nil {
		return nil, err
	}
	user, settings := accountToWire(acc)
	return connect.NewResponse(&nommiev1.GetMeResponse{User: user, Settings: settings}), nil
}

func (u userService) SetDisplayName(ctx context.Context, req *connect.Request[nommiev1.SetDisplayNameRequest]) (*connect.Response[nommiev1.SetDisplayNameResponse], error) {
	player, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	acc, err := u.accounts.SetDisplayName(ctx, player, req.Msg.GetDisplayName())
	if err != nil {
		return nil, accountError(err)
	}
	// The lobby's lists show the names of those seated, so they may have
	// changed too.
	u.announce(ctx, player, true)
	user, _ := accountToWire(acc)
	return connect.NewResponse(&nommiev1.SetDisplayNameResponse{User: user}), nil
}

func (u userService) SetSetting(ctx context.Context, req *connect.Request[nommiev1.SetSettingRequest]) (*connect.Response[nommiev1.SetSettingResponse], error) {
	player, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	change, err := changeFromWire(req.Msg)
	if err != nil {
		return nil, err
	}
	acc, err := u.accounts.Set(ctx, player, change)
	if err != nil {
		return nil, accountError(err)
	}
	// A change that set a value to what it was is announced too: a wake-up
	// is not a change, and the stream compares what it reads.
	u.announce(ctx, player, false)
	_, settings := accountToWire(acc)
	return connect.NewResponse(&nommiev1.SetSettingResponse{Settings: settings}), nil
}

// changeFromWire returns the change the request names. The interceptor has
// refused an enum that is set and unspecified or undefined.
func changeFromWire(req *nommiev1.SetSettingRequest) (account.Change, error) {
	switch setting := req.GetSetting().(type) {
	case *nommiev1.SetSettingRequest_ColourScheme:
		return account.ColourScheme{Value: colourSchemeFromWire(setting.ColourScheme)}, nil
	case *nommiev1.SetSettingRequest_Theme:
		return account.Theme{Value: themeFromWire(setting.Theme)}, nil
	case *nommiev1.SetSettingRequest_Locale:
		return account.Locale{Value: localeFromWire(setting.Locale)}, nil
	case *nommiev1.SetSettingRequest_ConfirmCardPlay:
		return account.ConfirmCardPlay{Value: setting.ConfirmCardPlay}, nil
	case *nommiev1.SetSettingRequest_PauseMs:
		return account.PauseMs{Value: setting.PauseMs}, nil
	case *nommiev1.SetSettingRequest_PauseBetweenTricks:
		return account.PauseBetweenTricks{Value: setting.PauseBetweenTricks}, nil
	case *nommiev1.SetSettingRequest_PauseAtRoundEnd:
		return account.PauseAtRoundEnd{Value: setting.PauseAtRoundEnd}, nil
	}
	return nil, invalid(errNoSetting, "setting")
}

// accountError names the field of a change the account service refused, or
// says that a name holds a hidden character or stacks too many marks. Any
// other error is returned as it is, and is answered as an internal fault: a caller with a session always
// has an account.
func accountError(err error) error {
	var name account.InvalidNameError
	var pause account.InvalidPauseError
	switch {
	case errors.As(err, &name):
		return invalid(err, "display_name")
	case errors.Is(err, nametext.ErrHidden):
		return apierror.Wrap(err, nommiev1.ErrorCode_ERROR_CODE_NAME_HIDDEN_CHARACTER)
	case errors.Is(err, nametext.ErrStacked):
		return apierror.Wrap(err, nommiev1.ErrorCode_ERROR_CODE_NAME_STACKED_MARKS)
	case errors.As(err, &pause):
		return invalid(err, "pause_ms")
	}
	return err
}

// announce tells every server process that the player's account changed,
// so that each of their open streams sends it.
func (u userService) announce(ctx context.Context, player engine.PlayerID, lobby bool) {
	announceUser(ctx, u.notifier, u.log, player, lobby)
}

// announceUser tells every server process that the user's account changed.
// A failure is logged and fails nothing: the streams find the change at
// their next silence.
func announceUser(ctx context.Context, notifier Notifier, log *slog.Logger, player engine.PlayerID, lobby bool) {
	// The change stands even if its caller has gone, so the news of it is
	// sent regardless, within a limit of its own.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), callTimeout)
	defer cancel()
	if err := notifier.UserChanged(ctx, player, lobby); err != nil {
		log.WarnContext(ctx, "a change to an account was not announced", "user_id", int64(player), "error", err)
	}
}

func (u userService) WatchUser(ctx context.Context, req *connect.Request[nommiev1.WatchUserRequest], stream *connect.ServerStream[nommiev1.WatchUserResponse]) error {
	player, err := caller(ctx)
	if err != nil {
		return err
	}
	return streamError(u.streams.Run(ctx, player, req.Msg.GetLastToken(), userSink{stream: stream}))
}

// A userSink sends what a stream of the account and waiting games says as
// the API's messages.
type userSink struct {
	stream *connect.ServerStream[nommiev1.WatchUserResponse]
}

func (s userSink) Account(acc storage.Account) error {
	user, settings := accountToWire(acc)
	return sendError(s.stream.Send(&nommiev1.WatchUserResponse{
		Message: &nommiev1.WatchUserResponse_Account{
			Account: &nommiev1.Account{User: user, Settings: settings},
		},
	}))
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
