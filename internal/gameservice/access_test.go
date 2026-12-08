//go:build integration

package gameservice_test

import (
	"errors"
	"testing"
	"time"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/engine"
)

// kind says which refusal a row expects.
type kind func(error) bool

func isErr[T error](err error) bool {
	var target T
	return errors.As(err, &target)
}

var (
	notSeated  kind = isErr[engine.NotSeatedError]
	notHost    kind = isErr[engine.NotHostError]
	noSeatBack kind = isErr[engine.NoSeatToTakeBackError]
)

// Adding an action to the engine adds one line to the table that fits it.

// A person with no seat who tries a move of the card game.
var strangerMoves = map[string]struct {
	action engine.Action
	want   kind
}{
	"Bid":         {engine.Bid{Tricks: 0}, notSeated},
	"ChooseTrump": {engine.ChooseTrump{Trump: engine.TrumpClubs}, notSeated},
	"PlayCard":    {engine.PlayCard{Card: engine.Card{Rank: engine.Ace, Suit: engine.Spades}}, notSeated},
}

// A change to the table that a person with no seat, or a seated person who is
// not the host, makes in the pregame. Join and TakeAISeat are absent: a
// stranger may make them.
var pregameChanges = map[string]struct {
	action        engine.TableAction
	strangerWants kind
	memberWants   kind // a seated player who is not the host; nil if allowed
}{
	"Leave":        {engine.Leave{}, notSeated, nil},
	"SetReady":     {engine.SetReady{Ready: true}, notSeated, nil},
	"AddAI":        {engine.AddAI{AI: ai.Default()}, notHost, notHost},
	"ChangeAI":     {engine.ChangeAI{Seat: 1, AI: ai.Default()}, notHost, notHost},
	"RemoveAI":     {engine.RemoveAI{Seat: 1}, notHost, notHost},
	"RemovePlayer": {engine.RemovePlayer{Player: 1}, notHost, notHost},
	"StartGame":    {engine.StartGame{}, notHost, notHost},
}

// A change to the table that a person with no seat makes in a started game.
// The others are refused for the phase whoever makes them.
var startedChanges = map[string]struct {
	action engine.TableAction
	want   kind
}{
	"Leave":        {engine.Leave{}, notSeated},
	"TakeSeatBack": {engine.TakeSeatBack{}, noSeatBack},
}

func TestStrangerAndNonHostAreRefused(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	pregameID, host := e.pregame()
	e.table(pregameID, host, engine.AddAI{AI: ai.Default()}) // seat 1
	guest := e.user()
	e.table(pregameID, guest, engine.Join{}) // seat 2
	startedID, _ := e.started(1)
	stranger := e.user()

	for name, row := range pregameChanges {
		t.Run("stranger "+name+" in the pregame", func(t *testing.T) {
			before := e.view(pregameID, stranger)
			_, err := e.svc.ChangeTable(t.Context(), pregameID, stranger, before.Version, row.action, time.Now())
			if err == nil || !row.strangerWants(err) {
				t.Fatalf("got %v", err)
			}
			sameGame(t, e.view(pregameID, stranger), before)
		})
		if row.memberWants == nil {
			continue
		}
		t.Run("guest "+name+" in the pregame", func(t *testing.T) {
			before := e.view(pregameID, guest)
			_, err := e.svc.ChangeTable(t.Context(), pregameID, guest, before.Version, row.action, time.Now())
			if err == nil || !row.memberWants(err) {
				t.Fatalf("got %v", err)
			}
			sameGame(t, e.view(pregameID, guest), before)
		})
	}
	for name, row := range startedChanges {
		t.Run("stranger "+name+" in a started game", func(t *testing.T) {
			before := e.view(startedID, stranger)
			_, err := e.svc.ChangeTable(t.Context(), startedID, stranger, before.Version, row.action, time.Now())
			if err == nil || !row.want(err) {
				t.Fatalf("got %v", err)
			}
			sameGame(t, e.view(startedID, stranger), before)
		})
	}
	for name, row := range strangerMoves {
		t.Run("stranger "+name, func(t *testing.T) {
			before := e.view(startedID, stranger)
			_, err := e.svc.Move(t.Context(), startedID, stranger, before.Version, row.action, time.Now())
			if err == nil || !row.want(err) {
				t.Fatalf("got %v", err)
			}
			sameGame(t, e.view(startedID, stranger), before)
		})
	}
}

func TestStrangerMayTakeAnAISeatInAFullPregame(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, host := e.pregame()
	e.table(id, host, engine.AddAI{AI: ai.Default()})
	e.table(id, e.user(), engine.Join{})
	e.table(id, e.user(), engine.Join{})
	stranger := e.user()

	c := e.table(id, stranger, engine.TakeAISeat{})
	if len(c.Events) == 0 {
		t.Fatal("taking the AI's seat produced no events")
	}
	v := e.view(id, stranger)
	if _, seated := viewerOf(v.View).Seat(); !seated {
		t.Fatal("the stranger has no seat after taking the AI's")
	}
	for _, o := range seatsOf(t, v.View) {
		if _, isAI := o.(engine.AI); isAI {
			t.Fatal("an AI still holds a seat")
		}
	}
}
