package stats

import (
	"cmp"
	"maps"
	"slices"

	"github.com/robpatriot/nommie/internal/engine"
)

const (
	// neededGames is how many person's games of theirs qualify a person.
	neededGames = 5
	// neededPeople is how many people must qualify for there to be
	// characters: one alone would be both the boldest and the most cautious.
	neededPeople = 2
	// neededChoices is how many trumps a person must have chosen to be the
	// one devoted to a trump. Only the highest bidder chooses, so someone who
	// bids low has few choices and could reach a high share by chance.
	neededChoices = 20
	// topPlaces is how many people the leaderboard lists.
	topPlaces = 5
)

// Characters names people for how they play, not how well. Each is nil when
// nobody holds it.
type Characters struct {
	// Boldest and MostCautious bid the highest and the lowest share of the
	// cards they held.
	Boldest, MostCautious *Character
	// ZeroSpecialist made the most zero bids, as a share of their rounds.
	ZeroSpecialist *Character
	// TrumpDevotee made the largest share of their choices of trump on one
	// option.
	TrumpDevotee *Character
}

// Character is who holds a character, and the share that gave it to them.
type Character struct {
	Holder engine.PlayerID
	Name   string // the holder's display name
	Share  Tally
	Trump  engine.Trump // the trump devotee's, and zero for the others
}

// Leaderboard ranks the people who qualify by their average final score.
type Leaderboard struct {
	// Places holds the first places, then the viewer's if it is below them.
	// Nobody else below them is named, so that nobody is shown as last.
	Places []Place
	// GamesNeeded is how many person's games a person needs to qualify, and
	// ViewerGames how many the viewer has.
	GamesNeeded, ViewerGames int
}

// Place is one person's place on the leaderboard.
type Place struct {
	Position int // shared by equal averages
	Player   engine.PlayerID
	Name     string
	Score    Mean
	Won      Tally // of the same games as the score
}

// person is what one person has done.
type person struct {
	id   engine.PlayerID
	name string

	// Of the person's games of theirs alone.
	score Mean
	won   Tally

	// Of all their own rounds, whichever game they are in.
	bid     Tally // tricks bid, of the cards held
	zeros   Tally // zero bids made, of the rounds
	choices map[engine.Trump]int
}

// person returns what the person has done so far, starting it the first time.
func (c *computation) person(id engine.PlayerID, name string) *person {
	p, found := c.people[id]
	if !found {
		p = &person{id: id, name: name, choices: make(map[engine.Trump]int)}
		c.people[id] = p
	}
	return p
}

// round adds one of the person's own rounds, played from the seat, which may
// have chosen the trump.
func (p *person) round(round engine.CompletedRound, seat engine.Seat, chose bool) {
	bid := round.Bids[seat]
	p.bid.Count += bid
	p.bid.Of += round.HandSize
	p.zeros.add(bid == 0 && round.Made[seat])
	if chose {
		p.choices[round.Trump]++
	}
}

// favourite returns the option the person chose most, as a share of all their
// choices of trump. Of two chosen equally often it is the first in the order
// the page lists them.
func (p *person) favourite() (engine.Trump, Tally) {
	var trump engine.Trump
	var share Tally
	for _, option := range []engine.Trump{
		engine.TrumpSpades, engine.TrumpHearts, engine.TrumpClubs, engine.TrumpDiamonds, engine.NoTrumps,
	} {
		chosen := p.choices[option]
		share.Of += chosen
		if chosen > share.Count {
			trump, share.Count = option, chosen
		}
	}
	return trump, share
}

// qualifying returns everyone who qualifies, in the order that settles a tie:
// more person's games first, then the lower user id, which is whoever
// registered first.
func (c *computation) qualifying() []*person {
	people := slices.Collect(maps.Values(c.people))
	people = slices.DeleteFunc(people, func(p *person) bool { return p.score.Count < neededGames })
	slices.SortFunc(people, func(a, b *person) int {
		return cmp.Or(cmp.Compare(b.score.Count, a.score.Count), cmp.Compare(a.id, b.id))
	})
	return people
}

// characters returns nil while too few people qualify. The people come in the
// order that settles a tie.
func characters(people []*person) *Characters {
	if len(people) < neededPeople {
		return nil
	}
	c := &Characters{}

	// The first of equals is the one kept, so the order settles a tie.
	boldest, cautious := people[0], people[0]
	for _, p := range people[1:] {
		if compareShares(p.bid, boldest.bid) > 0 {
			boldest = p
		}
		if compareShares(p.bid, cautious.bid) < 0 {
			cautious = p
		}
	}
	if compareShares(boldest.bid, cautious.bid) != 0 {
		c.Boldest = &Character{Holder: boldest.id, Name: boldest.name, Share: boldest.bid}
		c.MostCautious = &Character{Holder: cautious.id, Name: cautious.name, Share: cautious.bid}
	}

	for _, p := range people {
		if p.zeros.Count > 0 && (c.ZeroSpecialist == nil || compareShares(p.zeros, c.ZeroSpecialist.Share) > 0) {
			c.ZeroSpecialist = &Character{Holder: p.id, Name: p.name, Share: p.zeros}
		}
		trump, share := p.favourite()
		if share.Of >= neededChoices && (c.TrumpDevotee == nil || compareShares(share, c.TrumpDevotee.Share) > 0) {
			c.TrumpDevotee = &Character{Holder: p.id, Name: p.name, Share: share, Trump: trump}
		}
	}
	return c
}

// leaderboard ranks the people, who come in the order that settles a tie.
func (c *computation) leaderboard(people []*person) Leaderboard {
	board := Leaderboard{GamesNeeded: neededGames}
	if viewer, found := c.people[c.viewer]; found {
		board.ViewerGames = viewer.score.Count
	}
	// A stable sort leaves equal averages in the order they came in.
	ranked := slices.Clone(people)
	slices.SortStableFunc(ranked, func(a, b *person) int { return compareMeans(b.score, a.score) })
	position := 0
	for i, p := range ranked {
		if i == 0 || compareMeans(p.score, ranked[i-1].score) != 0 {
			position = i + 1
		}
		if i < topPlaces || p.id == c.viewer {
			board.Places = append(board.Places, Place{
				Position: position, Player: p.id, Name: p.name, Score: p.score, Won: p.won,
			})
		}
	}
	return board
}

// compareShares compares two shares exactly, by cross-multiplying: as
// fractions, equal ones could come out different. Neither may be of nothing.
func compareShares(a, b Tally) int { return cmp.Compare(a.Count*b.Of, b.Count*a.Of) }

// compareMeans compares two means as compareShares does two shares.
func compareMeans(a, b Mean) int { return cmp.Compare(a.Total*b.Count, b.Total*a.Count) }
