package simulator

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/robpatriot/nommie/internal/engine"
)

// madeUp is the game a stand-in returns for a number: different for each
// number, and cheap, since it plays nothing. Games 0, 1 and 2 have 3, 2 and
// 1 joint winners, so the sum of the shares of wins differs in its last
// digit when game 0 is added after games 1 to 3.
func madeUp(number int) Game {
	winners := []int{0, 1, 2}[:3-number%3]
	return Game{
		Number:  number,
		Scores:  [engine.Seats]int{number, number + 1, 2 * number, 7},
		Winners: winners,
	}
}

// madeUpBids is the bids a stand-in returns for a game: one for each seat,
// different for each number, so that a table that took a game twice or
// missed one would differ.
func madeUpBids(number int) []bidSample {
	samples := make([]bidSample, engine.Seats)
	for seat := range samples {
		samples[seat] = bidSample{seat: engine.Seat(seat), hand: 2 + number%12, position: seat + 1, chose: seat == number%4, trump: number%5 != 0, bid: number % 3, tricks: seat}
	}
	return samples
}

// fullRecord is the header followed by the made-up games 0 to games-1.
func fullRecord(t *testing.T, h Header, games int) []byte {
	t.Helper()
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	if err := encoder.Encode(h); err != nil {
		t.Fatal(err)
	}
	for number := range games {
		if err := encoder.Encode(madeUp(number)); err != nil {
			t.Fatal(err)
		}
	}
	return buf.Bytes()
}

// randomHeader is a run of four random players, whose cycle is one game.
func randomHeader(t *testing.T, games int) Header {
	t.Helper()
	return mustHeader(t, games, "random", "random", "random", "random")
}

// counted wraps a stand-in, counting the calls that have not yet returned.
type counted struct {
	inPlay atomic.Int64
	play   func(Header, int) (Game, []bidSample, error)
}

func (c *counted) call(h Header, number int) (Game, []bidSample, error) {
	c.inPlay.Add(1)
	defer c.inPlay.Add(-1)
	return c.play(h, number)
}

func (c *counted) checkAllReturned(t *testing.T) {
	t.Helper()
	if n := c.inPlay.Load(); n != 0 {
		t.Errorf("Run returned with %d calls of the stand-in still in play", n)
	}
}

func TestGamesFinishedOutOfOrderAreWrittenInOrder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := randomHeader(t, 8)
		var laterReturned sync.WaitGroup
		laterReturned.Add(3)
		play := func(_ Header, number int) (Game, []bidSample, error) {
			switch number {
			case 0:
				laterReturned.Wait()
			case 1, 2, 3:
				defer laterReturned.Done()
			}
			return madeUp(number), madeUpBids(number), nil
		}
		var buf bytes.Buffer
		report, bids, err := record(context.Background(), h, &buf, 4, play)
		if err != nil {
			t.Fatalf("run: %v", err)
		}
		if want := fullRecord(t, h, h.Games); !bytes.Equal(buf.Bytes(), want) {
			t.Errorf("record:\n%s\nwant:\n%s", buf.Bytes(), want)
		}
		serial, serialBids, err := record(context.Background(), h, io.Discard, 1, func(_ Header, number int) (Game, []bidSample, error) {
			return madeUp(number), madeUpBids(number), nil
		})
		if err != nil {
			t.Fatalf("run on one worker: %v", err)
		}
		if !reflect.DeepEqual(report, serial) {
			t.Errorf("report %+v, on one worker %+v", report, serial)
		}
		if !reflect.DeepEqual(bids, serialBids) {
			t.Errorf("table %+v, on one worker %+v", bids.Cells(), serialBids.Cells())
		}
	})
}

func TestFailedGameEndsTheRunWithACleanRecord(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := randomHeader(t, 40)
		err10, err12 := errors.New("game 10 failed"), errors.New("game 12 failed")
		// Game 12's error arrives first, so that the error returned is
		// shown to be the lowest-numbered and not the first to arrive.
		failed12 := make(chan struct{})
		stand := &counted{play: func(_ Header, number int) (Game, []bidSample, error) {
			switch number {
			case 10:
				<-failed12
				return Game{}, nil, err10
			case 12:
				defer close(failed12)
				return Game{}, nil, err12
			}
			return madeUp(number), madeUpBids(number), nil
		}}
		var buf bytes.Buffer
		_, _, err := record(context.Background(), h, &buf, 4, stand.call)
		if !errors.Is(err, err10) {
			t.Errorf("run returned %v, want game 10's error", err)
		}
		if want := fullRecord(t, h, 10); !bytes.Equal(buf.Bytes(), want) {
			t.Errorf("record:\n%s\nwant the header and games 0 to 9:\n%s", buf.Bytes(), want)
		}
		stand.checkAllReturned(t)
	})
}
