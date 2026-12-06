package api

import (
	"context"
	"errors"
	"fmt"

	"connectrpc.com/connect"

	"github.com/robpatriot/nommie/internal/apierror"
	"github.com/robpatriot/nommie/internal/gameservice"
	"github.com/robpatriot/nommie/internal/gamestream"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/storage"
)

func (g gameService) WatchGame(ctx context.Context, req *connect.Request[nommiev1.WatchGameRequest], stream *connect.ServerStream[nommiev1.WatchGameResponse]) error {
	player, err := caller(ctx)
	if err != nil {
		return err
	}
	id := storage.GameID(req.Msg.GetGameId())
	return streamError(g.streams.Run(ctx, id, player, req.Msg.GetLastVersion(), wireSink{id: id, stream: stream}))
}

// streamError names the errors a stream of a game ends with.
func streamError(err error) error {
	switch {
	case errors.Is(err, gamestream.ErrStopping):
		return apierror.Wrap(err, nommiev1.ErrorCode_ERROR_CODE_SERVICE_UNAVAILABLE)
	case errors.Is(err, gamestream.ErrReadTimeout):
		return apierror.Wrap(err, nommiev1.ErrorCode_ERROR_CODE_TIMEOUT)
	}
	return gameError(err)
}

// A wireSink sends what a stream of a game says as the API's messages.
type wireSink struct {
	id     storage.GameID
	stream *connect.ServerStream[nommiev1.WatchGameResponse]
}

func (s wireSink) Snapshot(viewed gameservice.Viewed) error {
	return s.send(&nommiev1.WatchGameResponse{
		Message: &nommiev1.WatchGameResponse_Snapshot{Snapshot: snapshot(s.id, viewed)},
	})
}

func (s wireSink) Heartbeat(version int64) error {
	return s.send(&nommiev1.WatchGameResponse{
		Message: &nommiev1.WatchGameResponse_Heartbeat{Heartbeat: &nommiev1.Heartbeat{Version: version}},
	})
}

func (s wireSink) Deleted() error {
	return s.send(&nommiev1.WatchGameResponse{
		Message: &nommiev1.WatchGameResponse_Deleted{Deleted: &nommiev1.GameDeleted{}},
	})
}

func (s wireSink) send(message *nommiev1.WatchGameResponse) error {
	return sendError(s.stream.Send(message))
}

// sendError marks a message that could not be sent as its caller having
// gone, which is no fault. A message the server could not encode is one, and
// is left to be answered as any other.
func sendError(err error) error {
	if err == nil || connect.CodeOf(err) == connect.CodeInternal {
		return err
	}
	return fmt.Errorf("%w: %w", errPageGone, err)
}
