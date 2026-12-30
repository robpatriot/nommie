// Package stats works out the figures of the stats page from the finished
// games. It is pure: it is given the games and opens nothing.
//
// Its words have one meaning throughout:
//
//   - A person's seat is one that names a person, whether they or an AI
//     standing in for them held it at the end. An added AI's seat names
//     nobody.
//   - An own round is a round in which no move of a person's seat was a
//     stand-in's. It is judged whole, because a stand-in's card decides
//     whether the person's bid is made.
//   - A person's game is one in which more than half the rounds are own
//     rounds of that person's seat, so that a short absence does not lose
//     them the game.
//   - A person qualifies, for the characters and the leaderboard, with enough
//     person's games of theirs.
//
// Every figure of how people play counts own rounds alone: AIs hold many
// seats, and their bids would drown people's.
package stats

import (
	"cmp"
	"slices"
	"time"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage"
)

// halfway is the round after which a game is half played.
const halfway = engine.Rounds / 2

// maxBid is the highest bid there can be: every trick of the largest hand.
const maxBid = 13

// Tally is how many of a number of instances something was true of.
type Tally struct {
	Count, Of int
}

func (t *Tally) add(counted bool) {
	t.Of++
	if counted {
		t.Count++
	}
}

// Compared is one figure for the viewer and for every other person. No
// instance is in both: with the viewer in the average, a keen player in a
// small group would be compared largely with themselves.
type Compared struct {
	Others, Viewer Tally
}

func (c *Compared) add(viewer, counted bool) {
	if viewer {
		c.Viewer.add(counted)
	} else {
		c.Others.add(counted)
	}
}

// Mean is a total over a number of instances.
type Mean struct {
	Total, Count int
}

func (m *Mean) add(value int) {
	m.Total += value
	m.Count++
}

// HandSize is how often people made their bid with a number of cards.
type HandSize struct {
	Cards int
	Made  Compared
}

// Trump is how people fared with one choice of trump.
type Trump struct {
	Trump engine.Trump
	// Chosen is how many of all the choices people made were this one.
	Chosen Compared
	// Made is how often the person who chose it made their bid.
	Made Compared
}

// Record is the best anyone has done at something. It says nothing of the
// game, which may be locked.
type Record struct {
	Holder engine.PlayerID
	Name   string // the holder's display name
	Value  int
	Ended  time.Time // when the game ended
}

// AI is how one personality is chosen and how it does.
type AI struct {
	Personality string // the stored label
	Name        string // as people read it
	Version     engine.AIVersion
	// Picked is how many of the added AIs' seats it filled, at any version.
	Picked Tally
	// The rest is of its current version alone, since versions play
	// differently.
	Score Mean
	Won   Tally
	Made  Tally
	// Beaten is how often a person finished above it. Each of a person's
	// games counts once for each such seat in it. A level score is no win.
	Beaten Compared
}

// Stats is every figure, as one viewer sees it.
type Stats struct {
	// Games, Rounds and Tricks count every finished game and every seat.
	Games, Rounds, Tricks int

	// Made is how often people made their bid, and the next four divide it:
	// by the bid, by the hand size, and by whether they dealt.
	Made       Compared
	ByBid      [maxBid + 1]Compared // indexed by the bid
	ByHandSize []HandSize           // smallest first
	Dealer     Compared
	NotDealer  Compared
	Trumps     []Trump

	// WinningScore and HalfwayLeader are of whole games, whoever played. A
	// game with no sole leader at halfway is not in HalfwayLeader.
	WinningScore  Mean
	HalfwayLeader Tally

	// Each record is nil when nobody holds it.
	HighestScore    *Record
	LongestRun      *Record // of consecutive own rounds of one game, each bid made
	HighestBid      *Record // of the bids made
	BiggestWin      *Record // the margin over second place, for a sole winner
	BiggestComeback *Record // the most points a winner was ever behind by

	// AIs holds every personality offered, in the order to offer them.
	AIs []AI

	Characters  *Characters // nil until enough people qualify
	Leaderboard Leaderboard
}

// Compute works out the figures for the viewer from every finished game.
func Compute(games []storage.PlayedGame, viewer engine.PlayerID) Stats {
	// A record is broken and never equalled, so the games are taken in the
	// order they ended.
	games = slices.Clone(games)
	slices.SortFunc(games, func(a, b storage.PlayedGame) int {
		return cmp.Or(a.Ended.Compare(b.Ended), cmp.Compare(a.ID, b.ID))
	})

	c := computation{viewer: viewer, people: make(map[engine.PlayerID]*person)}
	c.stats.Trumps = []Trump{
		{Trump: engine.TrumpClubs},
		{Trump: engine.TrumpDiamonds},
		{Trump: engine.TrumpHearts},
		{Trump: engine.TrumpSpades},
		{Trump: engine.NoTrumps},
	}
	// Every hand size is listed, one nobody has played included.
	for number := range engine.Rounds {
		// The number is always in range.
		cards, _ := engine.HandSize(number + 1)
		c.handSize(cards)
	}
	for _, label := range ai.Personalities() {
		name, _ := ai.Name(label)
		version, _ := ai.Version(label)
		c.stats.AIs = append(c.stats.AIs, AI{Personality: label, Name: name, Version: version})
	}
	for _, game := range games {
		c.game(game)
	}
	people := c.qualifying()
	c.stats.Characters = characters(people)
	c.stats.Leaderboard = c.leaderboard(people)
	return c.stats
}

type computation struct {
	viewer engine.PlayerID
	people map[engine.PlayerID]*person
	stats  Stats
}

func (c *computation) game(played storage.PlayedGame) {
	results := make([]engine.RoundResult, len(played.Rounds))
	for i, round := range played.Rounds {
		results[i] = round.RoundResult
	}
	rounds := engine.CompletedRounds(results)
	finished := engine.Finished{Game: engine.Game{Completed: results}}
	totals, winners := finished.Totals(), finished.Winners()

	c.stats.Games++
	c.stats.Rounds += len(rounds)
	for _, round := range rounds {
		for _, tricks := range round.Tricks {
			c.stats.Tricks += tricks
		}
	}
	c.stats.WinningScore.add(totals[winners[0]])
	half := engine.Finished{Game: engine.Game{Completed: results[:min(halfway, len(results))]}}
	if leaders := half.Winners(); len(leaders) == 1 {
		c.stats.HalfwayLeader.add(slices.Contains(winners, leaders[0]))
	}

	// The seats of the person's games in this one, for the AIs below.
	var people []engine.Seat
	for i, occupant := range played.Seats {
		seat := engine.Seat(i)
		person := personOf(occupant)
		if person == 0 {
			continue
		}
		own := c.ownRounds(played, rounds, seat, person)
		if 2*own <= engine.Rounds {
			continue
		}
		people = append(people, seat)
		totalled := c.person(person, played.Names[person])
		totalled.score.add(totals[seat])
		totalled.won.add(slices.Contains(winners, seat))
		hold := func(record **Record, value int) { improve(record, played, person, value) }
		hold(&c.stats.HighestScore, totals[seat])
		if !slices.Contains(winners, seat) {
			continue
		}
		if len(winners) == 1 {
			hold(&c.stats.BiggestWin, margin(totals, seat))
		}
		if behind := mostBehind(results, seat); behind > 0 {
			hold(&c.stats.BiggestComeback, behind)
		}
	}
	c.ais(played, rounds, totals, winners, people)
}

// ownRounds counts the own rounds of a person's seat into the figures of how
// people play and into the records held by a round, and returns how many
// there were.
func (c *computation) ownRounds(played storage.PlayedGame, rounds []engine.CompletedRound, seat engine.Seat, person engine.PlayerID) int {
	viewer := person == c.viewer
	own, run := 0, 0
	for i, round := range rounds {
		if played.Rounds[i].StoodIn[seat] {
			run = 0
			continue
		}
		own++
		c.person(person, played.Names[person]).round(round, seat, played.Rounds[i].TrumpSeat == seat)
		made, bid := round.Made[seat], round.Bids[seat]
		c.stats.Made.add(viewer, made)
		c.stats.ByBid[bid].add(viewer, made)
		c.handSize(round.HandSize).add(viewer, made)
		if round.Dealer == seat {
			c.stats.Dealer.add(viewer, made)
		} else {
			c.stats.NotDealer.add(viewer, made)
		}
		if played.Rounds[i].TrumpSeat == seat {
			for t := range c.stats.Trumps {
				trump := &c.stats.Trumps[t]
				chosen := trump.Trump == round.Trump
				trump.Chosen.add(viewer, chosen)
				if chosen {
					trump.Made.add(viewer, made)
				}
			}
		}
		if !made {
			run = 0
			continue
		}
		run++
		improve(&c.stats.LongestRun, played, person, run)
		improve(&c.stats.HighestBid, played, person, bid)
	}
	return own
}

// handSize returns the figure of a hand size, adding it in its place the
// first time.
func (c *computation) handSize(cards int) *Compared {
	i, found := slices.BinarySearchFunc(c.stats.ByHandSize, cards, func(h HandSize, cards int) int {
		return cmp.Compare(h.Cards, cards)
	})
	if !found {
		c.stats.ByHandSize = slices.Insert(c.stats.ByHandSize, i, HandSize{Cards: cards})
	}
	return &c.stats.ByHandSize[i].Made
}

// ais counts the seats of added AIs. people holds the seats whose game this
// was.
func (c *computation) ais(played storage.PlayedGame, rounds []engine.CompletedRound, totals [engine.Seats]int, winners, people []engine.Seat) {
	for i, occupant := range played.Seats {
		seat := engine.Seat(i)
		player, ok := occupant.(engine.AI)
		if !ok || personOf(occupant) != 0 {
			continue
		}
		at := slices.IndexFunc(c.stats.AIs, func(a AI) bool { return a.Personality == player.Personality })
		if at < 0 {
			// Not offered any more: it is in no share, so the shares of those
			// that are add up to the whole.
			continue
		}
		for other := range c.stats.AIs {
			c.stats.AIs[other].Picked.add(other == at)
		}
		stats := &c.stats.AIs[at]
		if player.Version != stats.Version {
			continue
		}
		stats.Score.add(totals[seat])
		stats.Won.add(slices.Contains(winners, seat))
		for _, round := range rounds {
			stats.Made.add(round.Made[seat])
		}
		for _, person := range people {
			stats.Beaten.add(personOf(played.Seats[person]) == c.viewer, totals[person] > totals[seat])
		}
	}
}

// personOf returns the person whose seat it is, or zero for an added AI's.
func personOf(occupant engine.Occupant) engine.PlayerID {
	switch o := occupant.(type) {
	case engine.Human:
		return o.Player
	case engine.AI:
		return o.Original.Player
	}
	return 0
}

// improve gives the record to the person if value beats it.
func improve(record **Record, played storage.PlayedGame, person engine.PlayerID, value int) {
	if *record != nil && value <= (*record).Value {
		return
	}
	*record = &Record{Holder: person, Name: played.Names[person], Value: value, Ended: played.Ended}
}

// margin returns how far the seat's total is above the best of the others.
func margin(totals [engine.Seats]int, seat engine.Seat) int {
	second := 0
	for other, total := range totals {
		if engine.Seat(other) != seat {
			second = max(second, total)
		}
	}
	return totals[seat] - second
}

// mostBehind returns the most points the seat was behind the leader after any
// round.
func mostBehind(results []engine.RoundResult, seat engine.Seat) int {
	var totals [engine.Seats]int
	behind := 0
	for _, result := range results {
		for other, score := range result.Scores {
			totals[other] += score
		}
		behind = max(behind, slices.Max(totals[:])-totals[seat])
	}
	return behind
}
