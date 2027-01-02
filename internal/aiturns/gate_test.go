package aiturns_test

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robpatriot/nommie/internal/aiturns"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/gameservice"
	"github.com/robpatriot/nommie/internal/storage"
)

// A gate is a game service and a notifier in which every call waits for the
// test to answer it, so that the test says which step ends when, and sees which
// steps have begun.

type kind string

const (
	reading    kind = "read"
	choosing   kind = "choose"
	storing    kind = "store"
	announcing kind = "announce"
	listing    kind = "list"
)

// answer is how one call ends. The zero answer is a read that finds an AI to
// act, a choice made, a move stored after which no AI is due, an announcement
// made and an empty list.
type answer struct {
	noAI   bool // the read finds no AI to act
	aiDue  bool // the store leaves another AI due
	ids    []storage.GameID
	err    error
	panics bool
}

// call is one call of the runner's.
type call struct {
	kind  kind
	id    storage.GameID  // zero for the list
	ctx   context.Context // nil for a choice, which is given none
	seq   int
	reply chan answer
	// waited and lobby are what an announcement says.
	waited []engine.PlayerID
	lobby  bool
}

func (c *call) String() string {
	if c.kind == listing {
		return string(listing)
	}
	return fmt.Sprintf("%s %d", c.kind, c.id)
}

type gate struct {
	t *testing.T

	mu      sync.Mutex
	seq     int
	pending []*call
	history []*call
	// open lets every call end at once.
	open bool

	log *recorder
}

// newGate returns a gate and a runner over it, stopped when the test ends.
func newGate(t *testing.T, limits aiturns.Limits) (*gate, *aiturns.Runner) {
	g := &gate{t: t, log: &recorder{}}
	r := aiturns.New(g, g, limits, slog.New(g.log))
	t.Cleanup(func() {
		g.letAll()
		if err := r.Stop(context.Background()); err != nil {
			t.Errorf("Stop returned %v", err)
		}
	})
	return g, r
}

func (g *gate) enter(c *call) answer {
	c.reply = make(chan answer, 1)
	g.mu.Lock()
	g.seq++
	c.seq = g.seq
	g.history = append(g.history, c)
	if g.open {
		g.mu.Unlock()
		return answer{noAI: true}
	}
	g.pending = append(g.pending, c)
	g.mu.Unlock()
	a := <-c.reply
	if a.panics {
		panic("the step went wrong")
	}
	return a
}

func (g *gate) ReadAITurn(ctx context.Context, id storage.GameID) (gameservice.AITurn, error) {
	a := g.enter(&call{kind: reading, id: id, ctx: ctx})
	if a.err != nil {
		return gameservice.AITurn{}, a.err
	}
	return gameservice.AITurn{Game: storage.Game{ID: id}, Due: !a.noAI}, nil
}

func (g *gate) ChooseAIMove(turn gameservice.AITurn) (gameservice.AIMove, error) {
	a := g.enter(&call{kind: choosing, id: turn.Game.ID})
	if a.err != nil {
		return gameservice.AIMove{}, a.err
	}
	return gameservice.AIMove{Game: turn.Game}, nil
}

func (g *gate) StoreAIMove(ctx context.Context, move gameservice.AIMove, _ time.Time) (gameservice.Change, error) {
	a := g.enter(&call{kind: storing, id: move.Game.ID, ctx: ctx})
	if a.err != nil {
		return gameservice.Change{}, a.err
	}
	return moved(a.aiDue), nil
}

func (g *gate) GameChanged(ctx context.Context, id storage.GameID, waited []engine.PlayerID, lobby bool) error {
	return g.enter(&call{kind: announcing, id: id, ctx: ctx, waited: waited, lobby: lobby}).err
}

func (g *gate) StartedWithAI(ctx context.Context) ([]storage.GameID, error) {
	a := g.enter(&call{kind: listing, ctx: ctx})
	return a.ids, a.err
}

// letAll ends every call in hand and every later one at once.
func (g *gate) letAll() {
	g.mu.Lock()
	g.open = true
	pending := g.pending
	g.pending = nil
	g.mu.Unlock()
	for _, c := range pending {
		c.reply <- answer{noAI: true}
	}
}

// inHand names the calls in hand, sorted.
func (g *gate) inHand() []string {
	synctest.Wait()
	g.mu.Lock()
	defer g.mu.Unlock()
	out := []string{}
	for _, c := range g.pending {
		out = append(out, c.String())
	}
	slices.Sort(out)
	return out
}

// want requires exactly the calls named to be in hand.
func (g *gate) want(names ...string) {
	g.t.Helper()
	want := append([]string{}, names...)
	slices.Sort(want)
	if got := g.inHand(); !slices.Equal(got, want) {
		g.t.Fatalf("the calls in hand are %v, want %v", got, want)
	}
}

// end answers the call in hand named and lets the runner go on.
func (g *gate) end(name string, a answer) {
	g.t.Helper()
	synctest.Wait()
	g.mu.Lock()
	i := slices.IndexFunc(g.pending, func(c *call) bool { return c.String() == name })
	if i < 0 {
		g.mu.Unlock()
		g.t.Fatalf("no %q is in hand; in hand: %v", name, g.inHand())
	}
	c := g.pending[i]
	g.pending = slices.Delete(g.pending, i, i+1)
	g.mu.Unlock()
	c.reply <- a
	synctest.Wait()
}

// ok ends each call named, in turn, with the zero answer.
func (g *gate) ok(names ...string) {
	g.t.Helper()
	for _, n := range names {
		g.end(n, answer{})
	}
}

// find returns the call in hand named.
func (g *gate) find(name string) *call {
	g.t.Helper()
	synctest.Wait()
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, c := range g.pending {
		if c.String() == name {
			return c
		}
	}
	g.t.Fatalf("no %q is in hand", name)
	return nil
}

// count is the number of calls ever begun under the name.
func (g *gate) count(name string) int {
	synctest.Wait()
	g.mu.Lock()
	defer g.mu.Unlock()
	n := 0
	for _, c := range g.history {
		if c.String() == name {
			n++
		}
	}
	return n
}

// begunAfter names the calls of the kinds given that began after the first
// mark calls.
func (g *gate) begunAfter(mark int, kinds ...kind) []string {
	synctest.Wait()
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []string
	for _, c := range g.history {
		if c.seq > mark && slices.Contains(kinds, c.kind) {
			out = append(out, c.String())
		}
	}
	return out
}

func (g *gate) mark() int {
	synctest.Wait()
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.seq
}
