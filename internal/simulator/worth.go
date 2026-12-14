package simulator

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"text/tabwriter"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/ai/reckoner"
	"github.com/robpatriot/nommie/internal/engine"
)

// SuitKind is how a card's suit stands to the round's trump.
type SuitKind int

const (
	// SuitTrump is a card of the trump suit.
	SuitTrump SuitKind = iota
	// SuitSide is a card of another suit in a round with a trump suit.
	SuitSide
	// SuitPlain is any card in a round played with no trumps.
	SuitPlain
)

var suitKindNames = [...]string{SuitTrump: "trump", SuitSide: "side", SuitPlain: "plain"}

func (k SuitKind) String() string { return kindName(suitKindNames[:], int(k), "SuitKind") }

// RankKind counts the cards of a card's suit that are higher than it and
// were not dealt to the same hand.
type RankKind int

const (
	// RankTop is a card with no such higher card.
	RankTop RankKind = iota
	// RankSecond is a card with one.
	RankSecond
	// RankThird is a card with two.
	RankThird
	// RankLow is a card with three or more.
	RankLow
)

var rankKindNames = [...]string{RankTop: "top", RankSecond: "second", RankThird: "third", RankLow: "low"}

func (k RankKind) String() string { return kindName(rankKindNames[:], int(k), "RankKind") }

// LengthBand is the number of cards of a card's suit dealt to its hand, the
// card included.
type LengthBand int

const (
	// LengthShort is one or two cards.
	LengthShort LengthBand = iota
	// LengthMedium is three or four.
	LengthMedium
	// LengthLong is five or more.
	LengthLong
)

var lengthBandNames = [...]string{LengthShort: "1-2", LengthMedium: "3-4", LengthLong: "5+"}

func (b LengthBand) String() string { return kindName(lengthBandNames[:], int(b), "LengthBand") }

func kindName(names []string, value int, typ string) string {
	if value >= 0 && value < len(names) {
		return names[value]
	}
	return fmt.Sprintf("%s(%d)", typ, value)
}

// classify returns the kinds of a card dealt in hand, in a round with the
// given trump. A higher rank beats a lower one of the same suit, so the
// higher cards a hand lacks are counted from the ranks alone.
func classify(card engine.Card, hand []engine.Card, trump engine.Trump) (SuitKind, RankKind, LengthBand) {
	suit := SuitPlain
	if trumpSuit, isSuit := trump.Suit(); isSuit {
		suit = SuitSide
		if card.Suit == trumpSuit {
			suit = SuitTrump
		}
	}
	higher := int(engine.Ace - card.Rank)
	length := 0
	for _, c := range hand {
		if c.Suit != card.Suit {
			continue
		}
		length++
		if c.Rank > card.Rank {
			higher--
		}
	}
	rank := RankKind(min(higher, int(RankLow)))
	band := LengthLong
	switch {
	case length <= 2:
		band = LengthShort
	case length <= 4:
		band = LengthMedium
	}
	return suit, rank, band
}

// worthSample is one card dealt to a Reckoner's seat in one round, with the
// chance the player gave it at the deal and whether it then won a trick.
type worthSample struct {
	seat   engine.Seat
	hand   int
	chose  bool
	suit   SuitKind
	rank   RankKind
	length LengthBand
	chance float64
	won    bool
}

// WorthCell sums the cards of one different player that share everything
// else the cell names.
type WorthCell struct {
	// Player is an index into the run's different players.
	Player int
	// Hand is the cards dealt to each seat in the round.
	Hand int
	// Chose is true when the seat chose trump in the round.
	Chose  bool
	Suit   SuitKind
	Rank   RankKind
	Length LengthBand
	// Count is the cards, Won those of them that won a trick, and Given the
	// sum of the chances the player gave them at the deal.
	Count int
	Won   int
	Given float64
}

// worthKey is a cell without its sums.
type worthKey struct {
	player, hand int
	chose        bool
	suit         SuitKind
	rank         RankKind
	length       LengthBand
}

type worthSums struct {
	count, won int
	given      float64
}

// WorthTable sets the chance a Reckoner gave each card dealt to it against
// whether the card won a trick, for each different player. It holds every
// combination that occurred, so that any cut of it can be printed.
type WorthTable struct {
	// Players are the different players, in the order first named.
	Players []Player
	sums    map[worthKey]worthSums
}

func newWorthTable(h Header) WorthTable {
	different, _ := distinct(h.Players)
	return WorthTable{Players: different, sums: make(map[worthKey]worthSums)}
}

// NewWorthTable returns the table of a run holding the cells given. Cells
// that differ only in their sums are added together.
func NewWorthTable(h Header, cells []WorthCell) (WorthTable, error) {
	if err := h.check(); err != nil {
		return WorthTable{}, err
	}
	t := newWorthTable(h)
	for _, c := range cells {
		if c.Player < 0 || c.Player >= len(t.Players) {
			return WorthTable{}, fmt.Errorf("cell %+v: the run has no player %d", c, c.Player)
		}
		if c.Count < 1 {
			return WorthTable{}, fmt.Errorf("cell %+v: a count is 1 or more", c)
		}
		if c.Won < 0 || c.Won > c.Count {
			return WorthTable{}, fmt.Errorf("cell %+v: won is from 0 to the count", c)
		}
		// Written so that NaN is refused too.
		if !(c.Given >= 0 && c.Given <= float64(c.Count)) {
			return WorthTable{}, fmt.Errorf("cell %+v: given is from 0 to the count", c)
		}
		k := worthKey{player: c.Player, hand: c.Hand, chose: c.Chose, suit: c.Suit, rank: c.Rank, length: c.Length}
		s := t.sums[k]
		t.sums[k] = worthSums{count: s.count + c.Count, won: s.won + c.Won, given: s.given + c.Given}
	}
	return t, nil
}

// add sums a game's samples, each for the player that held its seat, in the
// order given: Given is a sum of fractions, so the order is kept fixed.
func (t *WorthTable) add(seating arrangement, samples []worthSample) {
	for _, s := range samples {
		k := worthKey{player: seating[s.seat], hand: s.hand, chose: s.chose, suit: s.suit, rank: s.rank, length: s.length}
		sums := t.sums[k]
		sums.count++
		if s.won {
			sums.won++
		}
		sums.given += s.chance
		t.sums[k] = sums
	}
}

// Cells returns every cell with a count, in ascending order of player,
// hand, chose (false first), suit, rank and length.
func (t WorthTable) Cells() []WorthCell {
	cells := make([]WorthCell, 0, len(t.sums))
	for k, s := range t.sums {
		cells = append(cells, WorthCell{
			Player: k.player, Hand: k.hand, Chose: k.chose, Suit: k.suit, Rank: k.rank, Length: k.length,
			Count: s.count, Won: s.won, Given: s.given,
		})
	}
	slices.SortFunc(cells, func(a, b WorthCell) int {
		return cmp.Or(
			cmp.Compare(a.Player, b.Player),
			cmp.Compare(a.Hand, b.Hand),
			compareBool(a.Chose, b.Chose),
			cmp.Compare(a.Suit, b.Suit),
			cmp.Compare(a.Rank, b.Rank),
			cmp.Compare(a.Length, b.Length),
		)
	})
	return cells
}

// WorthCut is a way to divide a player's cards into groups.
type WorthCut int

const (
	// ByWorthHand groups cards by the cards dealt.
	ByWorthHand WorthCut = iota
	// ByWorthChose groups the cards of the seat that chose trump apart
	// from the others.
	ByWorthChose
	// BySuit groups cards by their suit kind.
	BySuit
	// ByRank groups cards by their rank kind.
	ByRank
	// ByLength groups cards by the length of their suit in the hand.
	ByLength
)

var worthCutNames = [...]string{ByWorthHand: "hand", ByWorthChose: "chose", BySuit: "suit", ByRank: "rank", ByLength: "length"}

func (c WorthCut) String() string { return kindName(worthCutNames[:], int(c), "WorthCut") }

// ParseWorthCuts reads cuts named and joined by commas, as in "suit,rank".
// The empty string is no cut.
func ParseWorthCuts(s string) ([]WorthCut, error) {
	return parseCuts[WorthCut](s, worthCutNames[:])
}

// WorthPrint says what a table of worth shows.
type WorthPrint struct {
	// Cuts divide each player's cards into groups, in the order given.
	Cuts []WorthCut
	// Player, when set, is the name of the one player to show.
	Player string
	// MinHand and MaxHand, when not both zero, keep the hand sizes from
	// one to the other inclusive.
	MinHand, MaxHand int
}

// value returns where a cell falls in a cut, as a number that sorts the
// groups: the chooser before the others, every kind in its own order.
func (c WorthCut) value(k worthKey) int {
	switch c {
	case ByWorthHand:
		return k.hand
	case ByWorthChose:
		if k.chose {
			return 0
		}
		return 1
	case BySuit:
		return int(k.suit)
	case ByRank:
		return int(k.rank)
	case ByLength:
		return int(k.length)
	}
	return 0
}

// label returns how a value of the cut is printed.
func (c WorthCut) label(value int) string {
	switch c {
	case ByWorthChose:
		return []string{"yes", "no"}[value]
	case BySuit:
		return SuitKind(value).String()
	case ByRank:
		return RankKind(value).String()
	case ByLength:
		return LengthBand(value).String()
	case ByWorthHand:
	}
	return fmt.Sprint(value)
}

// worthGroup is the cards of one player that share the values of the cuts.
type worthGroup struct {
	player int
	values []int
	sums   worthSums
}

// Print writes the table for a person to read: a line saying what the
// columns mean, then a row for each group of each player.
func (t WorthTable) Print(w io.Writer, o WorthPrint) error {
	only, err := onlyPlayer(t.Players, o.Player)
	if err != nil {
		return err
	}
	if o.MinHand > o.MaxHand {
		return fmt.Errorf("the hand sizes from %d to %d hold none", o.MinHand, o.MaxHand)
	}
	everyHand := o.MinHand == 0 && o.MaxHand == 0

	// The cells are summed in their own order, so that the sums of
	// fractions in a row do not depend on the order of a map.
	var ordered []*worthGroup
	groups := make(map[string]*worthGroup)
	for _, c := range t.Cells() {
		if only >= 0 && c.Player != only {
			continue
		}
		if !everyHand && (c.Hand < o.MinHand || c.Hand > o.MaxHand) {
			continue
		}
		k := worthKey{player: c.Player, hand: c.Hand, chose: c.Chose, suit: c.Suit, rank: c.Rank, length: c.Length}
		values := make([]int, len(o.Cuts))
		for i, cut := range o.Cuts {
			values[i] = cut.value(k)
		}
		id := fmt.Sprint(c.Player, values)
		g, ok := groups[id]
		if !ok {
			g = &worthGroup{player: c.Player, values: values}
			groups[id] = g
			ordered = append(ordered, g)
		}
		g.sums.count += c.Count
		g.sums.won += c.Won
		g.sums.given += c.Given
	}
	slices.SortFunc(ordered, func(a, b *worthGroup) int {
		return cmp.Or(cmp.Compare(a.player, b.player), slices.Compare(a.values, b.values))
	})

	if _, err := fmt.Fprintln(w, "given: the mean chance Reckoner gave a card at the deal of winning a trick, scaled as its bidding scales the hand of a seat that did not choose trump; won: the share that won one."); err != nil {
		return err
	}
	table := tabwriter.NewWriter(w, 0, 0, 2, ' ', tabwriter.AlignRight)
	heads := []string{"player"}
	for _, cut := range o.Cuts {
		heads = append(heads, cut.String())
	}
	heads = append(heads, "n", "given", "won", "diff")
	_, _ = fmt.Fprintln(table, strings.Join(heads, "\t")+"\t")
	for _, g := range ordered {
		cells := []string{t.Players[g.player].Name}
		for i, cut := range o.Cuts {
			cells = append(cells, cut.label(g.values[i]))
		}
		n := float64(g.sums.count)
		given, won := g.sums.given/n, float64(g.sums.won)/n
		cells = append(cells, fmt.Sprint(g.sums.count),
			fmt.Sprintf("%.3f", given), fmt.Sprintf("%.3f", won), fmt.Sprintf("%+.3f", won-given))
		_, _ = fmt.Fprintln(table, strings.Join(cells, "\t")+"\t")
	}
	return table.Flush()
}

// roundWorth follows one round through the engine's states and events, to
// set the chance each Reckoner gave a card at the deal against whether the
// card won a trick. The hands, the chooser, the trump and the cards that won
// are all read from the game as it is played, never worked out.
type roundWorth struct {
	samples []worthSample
	hand    int
	chooser engine.Seat
	trump   engine.Trump
	// dealt holds, for each Reckoner's seat, its hand at the deal with the
	// kind of each card; it is empty for any other seat.
	dealt [engine.Seats][]dealtCard
	// trick holds the card each seat has played to the trick in progress,
	// and won the cards that have won a trick this round.
	trick [engine.Seats]engine.Card
	won   map[engine.Card]bool
}

type dealtCard struct {
	worth  reckoner.CardWorth
	suit   SuitKind
	rank   RankKind
	length LengthBand
}

// read follows one move: state is the state after it and events what it
// gave. players are the game's players by seat.
func (r *roundWorth) read(players [engine.Seats]ai.Player, state engine.State, events []engine.Event) error {
	for _, event := range events {
		switch e := event.(type) {
		case engine.RoundStarted:
			hand, err := engine.HandSize(e.Number)
			if err != nil {
				return err
			}
			r.hand = hand
			r.dealt = [engine.Seats][]dealtCard{}
			r.won = make(map[engine.Card]bool)
		case engine.TrumpChosen:
			r.chooser, r.trump = e.Seat, e.Trump
			if err := r.deal(players, state); err != nil {
				return err
			}
		case engine.TrickStarted:
			r.trick = [engine.Seats]engine.Card{}
		case engine.CardPlayed:
			r.trick[e.Seat] = e.Card
		case engine.TrickWon:
			r.won[r.trick[e.Winner]] = true
		case engine.RoundScored:
			for seat, cards := range r.dealt {
				for _, d := range cards {
					r.samples = append(r.samples, worthSample{
						seat: engine.Seat(seat), hand: r.hand, chose: engine.Seat(seat) == r.chooser,
						suit: d.suit, rank: d.rank, length: d.length,
						chance: d.worth.Chance, won: r.won[d.worth.Card],
					})
				}
			}
			r.dealt = [engine.Seats][]dealtCard{}
		case engine.BidMade, engine.GameFinished,
			engine.PlayerJoined, engine.PlayerLeft, engine.ReadyChanged, engine.AIAdded, engine.AIRemoved,
			engine.AIChanged, engine.HostChanged, engine.GameStarted, engine.PlayerReturned, engine.GameAbandoned:
		}
	}
	return nil
}

// deal asks each Reckoner what its hand is worth, from the state that
// follows the choice of trump.
func (r *roundWorth) deal(players [engine.Seats]ai.Player, state engine.State) error {
	for seat, player := range players {
		rec, ok := player.(reckoner.Player)
		if !ok {
			continue
		}
		view, ok := engine.ViewFor(state, engine.SeatViewer(engine.Seat(seat))).(engine.PlayingView)
		if !ok {
			return fmt.Errorf("seat %d: no game in play once trump is chosen", seat)
		}
		worth, err := rec.DealWorth(view, engine.Seat(seat) == r.chooser)
		if err != nil {
			return fmt.Errorf("seat %d: %w", seat, err)
		}
		dealt := make([]dealtCard, len(worth))
		for i, cw := range worth {
			suit, rank, length := classify(cw.Card, view.Hand, r.trump)
			dealt[i] = dealtCard{worth: cw, suit: suit, rank: rank, length: length}
		}
		r.dealt[seat] = dealt
	}
	return nil
}

// ReplayWorth plays every game of a kept record again on the given number
// of workers, as Replay does, and sets the chance each Reckoner gave a card
// at the deal against whether the card then won a trick. It returns the
// report Run returned when it wrote the record and the table of worth. It
// refuses what Replay refuses, with the same errors.
func ReplayWorth(ctx context.Context, build Build, r *RecordReader, workers int) (Report, WorthTable, error) {
	if workers < 1 {
		return Report{}, WorthTable{}, fmt.Errorf("a replay needs at least one worker, not %d", workers)
	}
	h := r.Header()
	if err := checkBuild(h.Build, build); err != nil {
		return Report{}, WorthTable{}, err
	}
	table := newWorthTable(h)
	// The workers keep each game's samples here; the one goroutine that
	// checks the games in order takes them out and adds them to the table,
	// so that the sums do not depend on the number of workers.
	var mu sync.Mutex
	pending := make(map[int][]worthSample)
	play := func(h Header, number int) (Game, []bidSample, error) {
		follow := &roundWorth{}
		game, samples, _, err := followedNumber(h, number, follow)
		if err == nil {
			mu.Lock()
			pending[number] = follow.samples
			mu.Unlock()
		}
		return game, samples, err
	}
	check := checkAgainst(r)
	report, _, err := run(ctx, h, workers, play, func(game Game) error {
		if err := check(game); err != nil {
			return err
		}
		mu.Lock()
		samples := pending[game.Number]
		delete(pending, game.Number)
		mu.Unlock()
		table.add(h.seating(game.Number), samples)
		return nil
	})
	if err != nil {
		return Report{}, WorthTable{}, err
	}
	if err := checkEnd(r, h); err != nil {
		return Report{}, WorthTable{}, err
	}
	return report, table, nil
}
