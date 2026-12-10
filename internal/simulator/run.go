package simulator

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"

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

// Run plays every game of the run in order and writes the record to w: the
// header on the first line, then a line for each game. It stops between
// games when ctx is done, leaving a record that is cut short.
func Run(ctx context.Context, h Header, w io.Writer) (Summary, error) {
	if err := h.check(); err != nil {
		return Summary{}, err
	}
	encoder := json.NewEncoder(w)
	if err := encoder.Encode(h); err != nil {
		return Summary{}, fmt.Errorf("writing header: %w", err)
	}
	summary := newSummary(h)
	for number := range h.Games {
		if err := ctx.Err(); err != nil {
			return Summary{}, fmt.Errorf("stopped before game %d of %d: %w", number, h.Games, err)
		}
		game, err := Play(h, number)
		if err != nil {
			return Summary{}, err
		}
		if err := encoder.Encode(game); err != nil {
			return Summary{}, fmt.Errorf("writing game %d: %w", number, err)
		}
		summary.add(h.seating(number), game)
	}
	return summary, nil
}

// Play plays one game of the run. The same header and number always give the
// same game.
func Play(h Header, number int) (Game, error) {
	if err := h.check(); err != nil {
		return Game{}, err
	}
	if number < 0 || number >= h.Games {
		return Game{}, fmt.Errorf("game %d is not in a run of %d games", number, h.Games)
	}
	different, _ := distinct(h.Players)
	var players [engine.Seats]ai.Player
	for seat, player := range h.seating(number) {
		seated, err := different[player].seated()
		if err != nil {
			return Game{}, err
		}
		players[seat] = seated
	}
	game, err := play(gameSeed(h.Seed, number), players)
	if err != nil {
		return Game{}, fmt.Errorf("game %d: %w", number, err)
	}
	game.Number = number
	return game, nil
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
	// The labels decide who plays a seat only where no player is given, and
	// a seat with no player is a random player's.
	var seats [engine.Seats]engine.Occupant
	for seat := range seats {
		seats[seat] = engine.AI{Personality: ai.Random, Difficulty: ai.Strong}
	}
	start, _, err := engine.StartWithoutPregame(seed, seats)
	if err != nil {
		return Game{}, err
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
			return game, nil
		}
		seat, _ := engine.ToAct(state)
		turn, err := ai.TakeTurnWith(state, players)
		if err != nil {
			return Game{}, err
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
