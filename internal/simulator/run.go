package simulator

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/engine"
)

// Format names the layout of a record. It is the first field of a header.
const Format = "nommie-simulator/1"

// Build says what program played a run. A game replays identically only
// under the same code, Go version and processor type, so a record carries
// all three.
type Build struct {
	// Commit is the commit the program was built from, or empty when the
	// program does not know it.
	Commit string `json:"commit"`
	// Modified reports that the code differed from the commit, or that the
	// commit is not known: the record then cannot be tied to any code.
	Modified bool   `json:"modified"`
	Go       string `json:"go"`
	Arch     string `json:"arch"`
}

// Header is everything constant across a run. With a game's number it
// decides that game completely: its cards, its seating and every move.
type Header struct {
	Format string `json:"format"`
	Build  Build  `json:"build"`
	// Players are the four players in the order they were named. Seating
	// follows from this order, so it is part of what decides a game.
	Players [engine.Seats]Player `json:"players"`
	Seed    uint64               `json:"seed"`
	// Games is a whole number of seating cycles.
	Games int `json:"games"`
}

// Game is how one game of a run ended. Arrays are indexed by seat.
type Game struct {
	Number int               `json:"game"`
	Scores [engine.Seats]int `json:"scores"`
	// Winners are the seats the engine names as winners: more than one when
	// the top score is shared. They are whole numbers because a slice of
	// engine.Seat is a slice of bytes, which encoding/json writes as base64.
	Winners []int `json:"winners"`
	// Faults counts, for each seat, the moves its player failed to make
	// legally, each replaced by a fallback. It is absent when there were
	// none.
	Faults *[engine.Seats]int `json:"faults,omitempty"`
}

// NewHeader returns the header of a run of at least the given number of
// games. The number is rounded up to a whole number of seating cycles, so
// that the seating is balanced exactly.
func NewHeader(build Build, players [engine.Seats]Player, seed uint64, games int) (Header, error) {
	if games < 1 {
		return Header{}, errors.New("a run needs at least one game")
	}
	_, which := distinct(players)
	cycle := len(arrangements(which))
	if rest := games % cycle; rest != 0 {
		games += cycle - rest
	}
	return Header{Format: Format, Build: build, Players: players, Seed: seed, Games: games}, nil
}

// check reports why a header cannot be played. A header may have been read
// from a record and not made by NewHeader.
func (h Header) check() error {
	if h.Format != Format {
		return fmt.Errorf("record format %q is not %q", h.Format, Format)
	}
	for _, player := range h.Players {
		if _, err := player.seated(); err != nil {
			return err
		}
	}
	if cycle := h.Cycle(); h.Games < 1 || h.Games%cycle != 0 {
		return fmt.Errorf("%d games is not a whole number of the %d seatings", h.Games, cycle)
	}
	return nil
}

// Cycle returns the number of different seatings the run takes in turn.
func (h Header) Cycle() int {
	_, which := distinct(h.Players)
	return len(arrangements(which))
}

// window bounds how far ahead of the next game to be written a game may be
// handed out. Games that finish early are held until those before them are
// written, so without a bound a slow writer or one slow game would let the
// games held grow without limit. A held Game is about 100 bytes.
const window = 1024

// Run plays every game of the run on the given number of workers and writes
// the record to w: the header on the first line, then a line for each game,
// in the order of their numbers. The number of workers changes no byte of the
// record and nothing in the report. The timing beside the report is read
// from the clock and differs from one run to the next; nothing read from the
// clock reaches the record or the report.
//
// When ctx is done no further game is begun; the games already begun are
// played to their end and written, so the record is cut short with no gap.
// When a game fails, the record holds the games before the lowest-numbered
// failed game and that game's error is returned. When a write fails, nothing
// more is written. In every case Run returns only once every worker has
// finished.
func Run(ctx context.Context, h Header, w io.Writer, workers int) (Report, Timing, error) {
	if workers < 1 {
		return Report{}, Timing{}, fmt.Errorf("a run needs at least one worker, not %d", workers)
	}
	// Each game's times are added as it finishes, in whatever order the
	// workers finish. Counts, sums of whole durations and a longest do not
	// depend on that order.
	timing := newTiming(h)
	var mu sync.Mutex
	report, err := run(ctx, h, w, workers, func(h Header, number int) (Game, error) {
		game, spent, err := playNumber(h, number)
		if err == nil {
			mu.Lock()
			timing.add(h.seating(number), spent)
			mu.Unlock()
		}
		return game, err
	})
	if err != nil {
		return Report{}, Timing{}, err
	}
	return report, timing, nil
}

// played is one game as a worker hands it back.
type played struct {
	number int
	game   Game
	err    error
}

// run is Run with the function that plays a game given, so that tests can
// make a game block, fail or stop the run on demand.
func run(ctx context.Context, h Header, w io.Writer, workers int, play func(Header, int) (Game, error)) (Report, error) {
	report, err := NewReport(h)
	if err != nil {
		return Report{}, err
	}
	encoder := json.NewEncoder(w)
	if err := encoder.Encode(h); err != nil {
		return Report{}, fmt.Errorf("writing header: %w", err)
	}

	// A token is taken for each game handed out and returned for each game
	// written, so no game is handed out at or beyond the next game due plus
	// window. The next game due is always handed out before any later one,
	// so it finishes and frees a token: the bound cannot deadlock.
	tokens := make(chan struct{}, window)
	for range window {
		tokens <- struct{}{}
	}
	// stop is closed when the run ends early for a failed game or write,
	// so that the dispatcher hands out nothing more.
	stop := make(chan struct{})
	numbers := make(chan int)
	// The dispatcher and the workers are waited for together; results is
	// closed only once all of them have returned.
	var running sync.WaitGroup
	running.Go(func() {
		defer close(numbers)
		for number := range h.Games {
			// A test of its own, before each game: as one case of a select
			// beside a ready send it could lose, and a run whose context was
			// done from the start could play a game.
			if ctx.Err() != nil {
				return
			}
			select {
			case <-tokens:
			case <-stop:
				return
			case <-ctx.Done():
				return
			}
			select {
			case numbers <- number:
			case <-stop:
				return
			case <-ctx.Done():
				return
			}
		}
	})

	// Workers share nothing: Play builds each game's players afresh from the
	// header. Only this goroutine writes and adds to the report, in the
	// order of the numbers, so every sum in the report is added in the same
	// order as on one worker.
	results := make(chan played)
	for range min(workers, h.Games) {
		running.Go(func() {
			for number := range numbers {
				game, err := play(h, number)
				results <- played{number: number, game: game, err: err}
			}
		})
	}
	var closer sync.WaitGroup
	defer closer.Wait()
	closer.Go(func() {
		running.Wait()
		close(results)
	})

	held := make(map[int]played)
	next := 0
	var failure error
	// Every result is received, after a failure too, so that every worker
	// finishes before Run returns.
	for result := range results {
		if failure != nil {
			continue
		}
		held[result.number] = result
		for failure == nil {
			due, ok := held[next]
			if !ok {
				break
			}
			delete(held, next)
			if due.err != nil {
				failure = due.err
			} else if err := encoder.Encode(due.game); err != nil {
				failure = fmt.Errorf("writing game %d: %w", next, err)
			} else if err := report.Add(due.game); err != nil {
				failure = err
			} else {
				next++
				tokens <- struct{}{}
			}
		}
		if failure != nil {
			close(stop)
		}
	}
	if failure != nil {
		return Report{}, failure
	}
	// The dispatcher stops early only when stop is closed or ctx is done,
	// and stop is closed only on a failure.
	if next < h.Games {
		return Report{}, fmt.Errorf("stopped before game %d of %d: %w", next, h.Games, ctx.Err())
	}
	return report, nil
}

// Play plays one game of the run. The same header and number always give the
// same game.
func Play(h Header, number int) (Game, error) {
	game, _, err := playNumber(h, number)
	return game, err
}

// playNumber is Play with the time each seat spent on its decisions.
func playNumber(h Header, number int) (Game, [engine.Seats]spent, error) {
	if err := h.check(); err != nil {
		return Game{}, [engine.Seats]spent{}, err
	}
	if number < 0 || number >= h.Games {
		return Game{}, [engine.Seats]spent{}, fmt.Errorf("game %d is not in a run of %d games", number, h.Games)
	}
	different, _ := distinct(h.Players)
	var players [engine.Seats]ai.Player
	for seat, player := range h.seating(number) {
		seated, err := different[player].seated()
		if err != nil {
			return Game{}, [engine.Seats]spent{}, err
		}
		players[seat] = seated
	}
	game, times, err := timedPlay(gameSeed(h.Seed, number), players)
	if err != nil {
		return Game{}, [engine.Seats]spent{}, fmt.Errorf("game %d: %w", number, err)
	}
	game.Number = number
	return game, times, nil
}

// seating returns which of the run's distinct players holds each seat in a
// game.
func (h Header) seating(number int) arrangement {
	_, which := distinct(h.Players)
	all := arrangements(which)
	return all[number%len(all)]
}

// play plays a game from its seed with a player for each seat. A seat with
// no player given is played by the random player.
func play(seed engine.Seed, players [engine.Seats]ai.Player) (Game, error) {
	game, _, err := timedPlay(seed, players)
	return game, err
}

// timedPlay is play with the time each seat spent on its decisions. The
// clock is read around each turn and its readings go only to the times
// returned, never to the game.
func timedPlay(seed engine.Seed, players [engine.Seats]ai.Player) (Game, [engine.Seats]spent, error) {
	var times [engine.Seats]spent
	// The labels decide who plays a seat only where no player is given, and
	// a seat with no player is a random player's.
	var seats [engine.Seats]engine.Occupant
	for seat := range seats {
		seats[seat] = engine.AI{Personality: ai.Random, Difficulty: ai.Strong}
	}
	start, _, err := engine.StartWithoutPregame(seed, seats)
	if err != nil {
		return Game{}, times, err
	}

	var state engine.State = start
	var faults [engine.Seats]int
	faulted := false
	for {
		if finished, over := state.(engine.Finished); over {
			game := Game{Scores: finished.Totals()}
			for _, seat := range finished.Winners() {
				game.Winners = append(game.Winners, int(seat))
			}
			if faulted {
				game.Faults = &faults
			}
			return game, times, nil
		}
		seat, _ := engine.ToAct(state)
		started := time.Now()
		turn, err := ai.TakeTurnWith(state, players)
		times[seat].add(time.Since(started))
		if err != nil {
			return Game{}, times, err
		}
		if turn.Fault != nil {
			faults[seat]++
			faulted = true
		}
		state = turn.State
	}
}

// gameSeed returns the seed of a game: the source of its first dealer, its
// cards and every random choice its players make. Each game of a run has
// its own, so the games are independent of one another.
func gameSeed(run uint64, number int) engine.Seed {
	h := sha256.New()
	h.Write([]byte("nommie/simulator/game/v1"))
	var numbers [16]byte
	binary.BigEndian.PutUint64(numbers[:8], run)
	binary.BigEndian.PutUint64(numbers[8:], uint64(number))
	h.Write(numbers[:])
	return engine.Seed(h.Sum(nil))
}
