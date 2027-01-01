package liveness

import (
	"context"
	"time"
)

// An Outcome is what one step of a stream came to.
type Outcome int

const (
	// Quiet says that nothing was sent.
	Quiet Outcome = iota
	// Sent says that at least one message was sent.
	Sent
	// Ended says that the stream is over, without an error.
	Ended
)

// A Follower is one stream: it decides what is sent, and Follow when. An
// error from any of its methods ends the stream with that error.
type Follower interface {
	// Watch begins the watch for changes. It returns a channel that receives
	// whenever there may be one, and a function that ends the watch.
	Watch() (changed <-chan struct{}, stop func(), err error)
	// Open sends the first message. The page takes a new stream that stays
	// silent for a dead one, so there is always something to send.
	Open(ctx context.Context) (Outcome, error)
	// Changed sends what has changed. A wake-up is not a change, so there
	// may be nothing.
	Changed(ctx context.Context) (Outcome, error)
	// Silent is called when nothing has been sent for HeartbeatInterval. It
	// sends a change that went unannounced, or else a heartbeat.
	Silent(ctx context.Context) (Outcome, error)
}

// Follow runs a stream until ctx ends, the server stops, or the stream ends
// or fails. Closing stopping says that the server stops; nil never does.
//
// It returns nil when the stream ended and when the server stopped, and
// ctx's error when ctx ended. A stream opened once the server has begun to
// stop is refused with ErrStopping.
func Follow(ctx context.Context, stopping <-chan struct{}, f Follower) error {
	select {
	case <-stopping:
		// Ending this stream cleanly would have the page open another at
		// once, on a server that is leaving.
		return ErrStopping
	default:
	}

	// Watch before the first read, so that a change that commits between the
	// two still wakes the stream.
	changed, stop, err := f.Watch()
	if err != nil {
		return err
	}
	defer stop()

	outcome, err := f.Open(ctx)
	if err != nil || outcome == Ended {
		return err
	}

	silence := time.NewTimer(HeartbeatInterval)
	defer silence.Stop()
	for {
		silent := false
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-stopping:
			return nil
		case <-changed:
			outcome, err = f.Changed(ctx)
		case <-silence.C:
			silent = true
			outcome, err = f.Silent(ctx)
		}
		if err != nil || outcome == Ended {
			return err
		}
		// Only a message breaks the silence. A wake-up that found nothing
		// new leaves the heartbeat due when it was, or wake-ups arriving
		// often enough would hold it off for good. A silence that has run
		// out always begins again, or the stream would never look for itself
		// again.
		if silent || outcome == Sent {
			silence.Reset(HeartbeatInterval)
		}
	}
}
