package simulator

import (
	"cmp"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/robpatriot/nommie/internal/engine"
)

// bidSample is one seat's bid in one round, set against the tricks it won.
type bidSample struct {
	seat     engine.Seat
	hand     int
	position int
	chose    bool
	trump    bool
	bid      int
	tricks   int
}

// BidCell counts the bids of one different player that share everything
// else the cell names.
type BidCell struct {
	// Player is an index into the run's different players.
	Player int
	// Hand is the cards dealt to each seat in the round.
	Hand int
	// Position is the bidder's place in the round's order of bidding, from
	// 1; the dealer bids last.
	Position int
	// Chose is true when the bidder chose trump in the round, and Trump
	// when the round was played with a trump suit rather than no trumps.
	Chose, Trump bool
	Bid, Tricks  int
	Count        int
}

// bidKey is a cell without its count.
type bidKey struct {
	player, hand, position int
	chose, trump           bool
	bid, tricks            int
}

// BidTable counts every bid of a run against the tricks the bidder then
// won, for each different player. It holds every combination that occurred,
// so that any cut of it can be printed.
type BidTable struct {
	// Players are the different players, in the order first named.
	Players []Player
	counts  map[bidKey]int
}

func newBidTable(h Header) BidTable {
	different, _ := distinct(h.Players)
	return BidTable{Players: different, counts: make(map[bidKey]int)}
}

// NewBidTable returns the table of a run holding the cells given. Cells
// that differ only in their count are added together.
func NewBidTable(h Header, cells []BidCell) (BidTable, error) {
	if err := h.check(); err != nil {
		return BidTable{}, err
	}
	t := newBidTable(h)
	for _, c := range cells {
		if c.Player < 0 || c.Player >= len(t.Players) {
			return BidTable{}, fmt.Errorf("cell %+v: the run has no player %d", c, c.Player)
		}
		if c.Count < 1 {
			return BidTable{}, fmt.Errorf("cell %+v: a count is 1 or more", c)
		}
		t.counts[keyOf(c)] += c.Count
	}
	return t, nil
}

func keyOf(c BidCell) bidKey {
	return bidKey{player: c.Player, hand: c.Hand, position: c.Position, chose: c.Chose, trump: c.Trump, bid: c.Bid, tricks: c.Tricks}
}

// add counts a game's samples, each for the player that held its seat.
func (t *BidTable) add(seating arrangement, samples []bidSample) {
	for _, s := range samples {
		t.counts[bidKey{
			player: seating[s.seat], hand: s.hand, position: s.position,
			chose: s.chose, trump: s.trump, bid: s.bid, tricks: s.tricks,
		}]++
	}
}

// Cells returns every cell with a count, in ascending order of player,
// hand, position, chose, trump, bid and tricks, false before true.
func (t BidTable) Cells() []BidCell {
	cells := make([]BidCell, 0, len(t.counts))
	for k, count := range t.counts {
		cells = append(cells, BidCell{
			Player: k.player, Hand: k.hand, Position: k.position,
			Chose: k.chose, Trump: k.trump, Bid: k.bid, Tricks: k.tricks, Count: count,
		})
	}
	slices.SortFunc(cells, func(a, b BidCell) int {
		return cmp.Or(
			cmp.Compare(a.Player, b.Player),
			cmp.Compare(a.Hand, b.Hand),
			cmp.Compare(a.Position, b.Position),
			compareBool(a.Chose, b.Chose),
			compareBool(a.Trump, b.Trump),
			cmp.Compare(a.Bid, b.Bid),
			cmp.Compare(a.Tricks, b.Tricks),
		)
	})
	return cells
}

// compareBool orders false before true.
func compareBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case !a:
		return -1
	}
	return 1
}

// BidCut is a way to divide a player's bids into groups.
type BidCut int

const (
	// ByHand groups bids by the cards dealt.
	ByHand BidCut = iota
	// ByPosition groups bids by the place in the order of bidding.
	ByPosition
	// ByChose groups the bids of the player that chose trump apart from
	// the others.
	ByChose
	// ByTrump groups bids by whether the round had a trump suit.
	ByTrump
)

var cutNames = [...]string{ByHand: "hand", ByPosition: "position", ByChose: "chose", ByTrump: "trump"}

func (c BidCut) String() string {
	if c >= 0 && int(c) < len(cutNames) {
		return cutNames[c]
	}
	return fmt.Sprintf("BidCut(%d)", int(c))
}

// ParseBidCuts reads cuts named and joined by commas, as in "hand,chose".
// The empty string is no cut.
func ParseBidCuts(s string) ([]BidCut, error) {
	return parseCuts[BidCut](s, cutNames[:])
}

// parseCuts reads cuts named and joined by commas, each the index of its
// name in names.
func parseCuts[C ~int](s string, names []string) ([]C, error) {
	if s == "" {
		return nil, nil
	}
	var cuts []C
	for item := range strings.SplitSeq(s, ",") {
		if item == "" {
			return nil, fmt.Errorf("%q holds an empty cut", s)
		}
		at := slices.Index(names, item)
		if at < 0 {
			return nil, fmt.Errorf("unknown cut %q; the cuts are %s", item, strings.Join(names, ", "))
		}
		if slices.Contains(cuts, C(at)) {
			return nil, fmt.Errorf("cut %q is given twice", item)
		}
		cuts = append(cuts, C(at))
	}
	return cuts, nil
}

// BidPrint says what a table of bids shows.
type BidPrint struct {
	// Cuts divide each player's bids into groups, in the order given.
	Cuts []BidCut
	// Player, when set, is the name of the one player to show.
	Player string
	// EachBid shows a row for each bid made in a group as well as the row
	// for all of them.
	EachBid bool
}

// value returns where a cell falls in a cut, as a number that sorts the
// groups: hand and position by their numbers, the chooser before the
// others, a trump suit before no trumps.
func (c BidCut) value(k bidKey) int {
	switch c {
	case ByHand:
		return k.hand
	case ByPosition:
		return k.position
	case ByChose:
		if k.chose {
			return 0
		}
		return 1
	case ByTrump:
		if k.trump {
			return 0
		}
		return 1
	}
	return 0
}

// label returns how a value of the cut is printed.
func (c BidCut) label(value int) string {
	switch c {
	case ByChose:
		return []string{"yes", "no"}[value]
	case ByTrump:
		return []string{"suit", "none"}[value]
	case ByHand, ByPosition:
	}
	return fmt.Sprint(value)
}

// bidRow sums the samples of one row.
type bidRow struct {
	n, made      int
	high, low    [3]int
	bids, tricks int
	lost         int
}

func (r *bidRow) add(k bidKey, count int) {
	r.n += count
	r.bids += count * k.bid
	r.tricks += count * k.tricks
	switch over := k.bid - k.tricks; {
	case over == 0:
		r.made += count
	case over > 0:
		r.high[min(over, 3)-1] += count
	default:
		r.low[min(-over, 3)-1] += count
	}
	// Making the bid would have scored the bid and the bonus; a round
	// scores a point for each trick, and the bonus only for a bid made.
	scored := k.tricks
	if k.tricks == k.bid {
		scored += engine.ExactBidBonus
	}
	r.lost += count * (k.bid + engine.ExactBidBonus - scored)
}

// group is the samples of one player that share the values of the cuts.
type group struct {
	player int
	values []int
	all    bidRow
	byBid  map[int]*bidRow
}

// Print writes the table for a person to read: a line saying what the
// columns mean, then a row for each group of each player.
func (t BidTable) Print(w io.Writer, o BidPrint) error {
	only, err := onlyPlayer(t.Players, o.Player)
	if err != nil {
		return err
	}

	groups := make(map[string]*group)
	for k, count := range t.counts {
		if only >= 0 && k.player != only {
			continue
		}
		values := make([]int, len(o.Cuts))
		for i, cut := range o.Cuts {
			values[i] = cut.value(k)
		}
		id := fmt.Sprint(k.player, values)
		g, ok := groups[id]
		if !ok {
			g = &group{player: k.player, values: values, byBid: make(map[int]*bidRow)}
			groups[id] = g
		}
		g.all.add(k, count)
		row, ok := g.byBid[k.bid]
		if !ok {
			row = &bidRow{}
			g.byBid[k.bid] = row
		}
		row.add(k, count)
	}
	ordered := make([]*group, 0, len(groups))
	for _, g := range groups {
		ordered = append(ordered, g)
	}
	slices.SortFunc(ordered, func(a, b *group) int {
		return cmp.Or(cmp.Compare(a.player, b.player), slices.Compare(a.values, b.values))
	})

	if _, err := fmt.Fprintln(w, "high: the bid was more than the tricks won; low: fewer. lost: points short of making the bid, the bid plus 10 less the round's score."); err != nil {
		return err
	}
	table := tabwriter.NewWriter(w, 0, 0, 2, ' ', tabwriter.AlignRight)
	heads := []string{"player"}
	for _, cut := range o.Cuts {
		heads = append(heads, cut.String())
	}
	if o.EachBid {
		heads = append(heads, "bid")
	}
	heads = append(heads, "n", "made", "high 1", "high 2", "high 3+", "low 1", "low 2", "low 3+", "mean bid", "mean tricks", "lost")
	_, _ = fmt.Fprintln(table, strings.Join(heads, "\t")+"\t")
	for _, g := range ordered {
		lead := []string{t.Players[g.player].Name}
		for i, cut := range o.Cuts {
			lead = append(lead, cut.label(g.values[i]))
		}
		if o.EachBid {
			bids := make([]int, 0, len(g.byBid))
			for bid := range g.byBid {
				bids = append(bids, bid)
			}
			slices.Sort(bids)
			for _, bid := range bids {
				writeBidRow(table, append(slices.Clone(lead), fmt.Sprint(bid)), *g.byBid[bid])
			}
			writeBidRow(table, append(lead, "all"), g.all)
		} else {
			writeBidRow(table, lead, g.all)
		}
	}
	return table.Flush()
}

// onlyPlayer returns the index of the player named name, or -1 when name
// is empty, which keeps every player.
func onlyPlayer(players []Player, name string) (int, error) {
	if name == "" {
		return -1, nil
	}
	names := make([]string, len(players))
	for i, player := range players {
		if player.Name == name {
			return i, nil
		}
		names[i] = player.Name
	}
	return -1, fmt.Errorf("no player is named %q; the players are %s", name, strings.Join(names, ", "))
}

func writeBidRow(w io.Writer, lead []string, r bidRow) {
	n := float64(r.n)
	share := func(count int) string { return fmt.Sprintf("%.1f%%", 100*float64(count)/n) }
	cells := append(lead, fmt.Sprint(r.n), share(r.made),
		share(r.high[0]), share(r.high[1]), share(r.high[2]),
		share(r.low[0]), share(r.low[1]), share(r.low[2]),
		fmt.Sprintf("%.2f", float64(r.bids)/n), fmt.Sprintf("%.2f", float64(r.tricks)/n), fmt.Sprintf("%.2f", float64(r.lost)/n))
	_, _ = fmt.Fprintln(w, strings.Join(cells, "\t")+"\t")
}
