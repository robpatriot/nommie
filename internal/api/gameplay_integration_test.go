//go:build integration

package api_test

import (
	"slices"
	"strconv"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
)

// gameHandSizes is the hand size of each round, from docs/game-rules.md.
var gameHandSizes = [26]int32{
	13, 12, 11, 10, 9, 8, 7, 6, 5, 4, 3,
	2, 2, 2, 2,
	3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13,
}

// gameRun plays one game through the API, choosing each move only from what
// the snapshot of the player to act offers, and checks the snapshots on the
// way against docs/game-rules.md.
type gameRun struct {
	t         *testing.T
	tb        *gameTable
	spectator *gamer
	moves     int
	// dealt holds the cards each seat first showed in a round.
	dealt  map[int32]*[4]map[string]bool
	probed map[string]bool
}

func TestAWholeGamePlayedThroughTheAPI(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	tb := g.startedTable("Ann", "Ben", "Cat", "Don")
	run := &gameRun{
		t: t, tb: tb, spectator: g.person("Sid"),
		dealt: map[int32]*[4]map[string]bool{}, probed: map[string]bool{},
	}
	run.play()
}

func (r *gameRun) play() {
	t, tb := r.t, r.tb
	snap := tb.seats[0].game(tb.id)
	for ; snap.GetFinished() == nil; r.moves++ {
		if r.moves > 1200 {
			t.Fatalf("the game has not finished after %d moves", r.moves)
		}
		actor, own := tb.toAct(snap)
		r.inspect(actor, own)
		n := r.moves*7 + 3
		if own.GetBidding() != nil && roundOf(own).GetNumber() <= 3 {
			// Everyone bids 0 in the first three rounds, so that the zero-bid
			// limit bites in the fourth.
			n = -1
		}
		picked := tb.move(actor, own, n)
		post := actor.game(tb.id)
		r.effect(own, picked, post)
		snap = post
	}
	r.finished(snap)
}

// ---- checks before a move ----

func (r *gameRun) inspect(actor *gamer, own *nommiev1.GameSnapshot) {
	t := r.t
	t.Helper()
	rd := roundOf(own)
	number := rd.GetNumber()
	if number < 1 || number > 26 {
		t.Fatalf("round %d", number)
	}
	hs := gameHandSizes[number-1]
	if rd.GetHandSize() != hs {
		t.Errorf("round %d has hand size %d, want %d", number, rd.GetHandSize(), hs)
	}
	if own.GetViewer().GetSeat() != rd.GetToAct() {
		t.Errorf("the player to act views from %v, to act is %v", own.GetViewer().GetSeat(), rd.GetToAct())
	}
	seat := int(rd.GetToAct()) - 1
	if len(rd.GetCardsHeld()) != 4 || int32(len(rd.GetHand())) != rd.GetCardsHeld()[seat] {
		t.Errorf("the player to act holds %d cards, cards_held says %v", len(rd.GetHand()), rd.GetCardsHeld())
	}
	if offered(own) == 0 {
		t.Errorf("the seat to act is offered nothing in %v", phaseOf(own))
	}
	full := r.moves%53 == 0
	switch {
	case own.GetBidding() != nil:
		r.inspectBidding(own)
		full = full || len(own.GetBidding().GetBids()) == 0
	case own.GetTrumpSelection() != nil:
		r.inspectTrump(own)
		full = true
	case own.GetPlaying() != nil:
		r.inspectPlaying(own)
		full = full || (len(own.GetPlaying().GetTricks()) == 0 && len(own.GetPlaying().GetPlays()) == 0)
	}
	if full {
		r.everyone(actor, own)
	}
	r.probes(actor, own)
}

func (r *gameRun) inspectBidding(own *nommiev1.GameSnapshot) {
	t := r.t
	b := own.GetBidding()
	rd := b.GetRound()
	hs := rd.GetHandSize()
	bids := b.GetBids()
	// The seat left of the dealer bids first and the dealer last.
	first := int(rd.GetDealer()) % 4
	for k, sb := range bids {
		if want := nommiev1.Seat((first+k)%4 + 1); sb.GetSeat() != want {
			t.Errorf("bid %d was made by %v, want %v", k+1, sb.GetSeat(), want)
		}
	}
	if want := nommiev1.Seat((first+len(bids))%4 + 1); rd.GetToAct() != want {
		t.Errorf("to act is %v after %d bids, want %v", rd.GetToAct(), len(bids), want)
	}
	if int32(len(b.GetOptions())) != hs+1 {
		t.Fatalf("%d bids offered for a hand of %d, want every bid from 0 to %d", len(b.GetOptions()), hs, hs)
	}
	sum := int32(0)
	for _, sb := range bids {
		sum += sb.GetTricks()
	}
	completed := b.GetGame().GetCompleted()
	seat := int(rd.GetToAct()) - 1
	// "Not more than three rounds in a row": after three bids of 0 in a row
	// the next bid must be at least 1.
	zeroBlocked := len(completed) >= 3
	for _, res := range completed[max(0, len(completed)-3):] {
		if res.GetBids()[seat] != 0 {
			zeroBlocked = false
		}
	}
	isDealer := len(bids) == 3
	for i, o := range b.GetOptions() {
		if o.GetTricks() != int32(i) {
			t.Errorf("option %d offers a bid of %d", i, o.GetTricks())
		}
		dealerSum := isDealer && sum+o.GetTricks() == hs
		zero := o.GetTricks() == 0 && zeroBlocked
		got := o.GetRefused()
		if (got != nommiev1.BidReason_BID_REASON_UNSPECIFIED) != (dealerSum || zero) {
			t.Errorf("round %d, bid %d: refused=%v, but the rules refuse it only if dealer-sum=%v or zero-limit=%v",
				rd.GetNumber(), o.GetTricks(), got, dealerSum, zero)
		}
		if dealerSum && !zero && got != nommiev1.BidReason_BID_REASON_DEALER_SUM {
			t.Errorf("bid %d makes the bids add up to the hand size, refused for %v", o.GetTricks(), got)
		}
		if zero && !dealerSum && got != nommiev1.BidReason_BID_REASON_ZERO_LIMIT {
			t.Errorf("bid 0 after three zeros, refused for %v", got)
		}
	}
}

// winnerOf returns the seat that bid highest, the earliest bidder winning a tie.
func winnerOf(dealer nommiev1.Seat, bids []int32) int {
	first := int(dealer) % 4
	winner := first
	for k := 1; k < 4; k++ {
		if idx := (first + k) % 4; bids[idx] > bids[winner] {
			winner = idx
		}
	}
	return winner
}

func (r *gameRun) inspectTrump(own *nommiev1.GameSnapshot) {
	t := r.t
	ts := own.GetTrumpSelection()
	rd := ts.GetRound()
	if len(ts.GetBids()) != 4 {
		t.Fatalf("trump selection lists %d bids", len(ts.GetBids()))
	}
	if want := nommiev1.Seat(winnerOf(rd.GetDealer(), ts.GetBids()) + 1); rd.GetToAct() != want {
		t.Errorf("bids %v, dealer %v: the winning bidder is %v, to act is %v", ts.GetBids(), rd.GetDealer(), want, rd.GetToAct())
	}
	want := []nommiev1.Trump{
		nommiev1.Trump_TRUMP_CLUBS, nommiev1.Trump_TRUMP_DIAMONDS, nommiev1.Trump_TRUMP_HEARTS,
		nommiev1.Trump_TRUMP_SPADES, nommiev1.Trump_TRUMP_NONE,
	}
	got := slices.Clone(ts.GetChoices())
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("trumps offered %v, want the four suits and no trumps", ts.GetChoices())
	}
}

// trickWinner decides a completed trick from docs/game-rules.md: the highest
// trump if any was played, otherwise the highest card of the suit led.
func trickWinner(trump nommiev1.Trump, tr *nommiev1.Trick) nommiev1.Seat {
	trumpSuit := nommiev1.Suit_SUIT_UNSPECIFIED
	if trump != nommiev1.Trump_TRUMP_NONE {
		trumpSuit = nommiev1.Suit(trump) // the suits and the trumps share their numbers
	}
	lead := tr.GetCards()[tr.GetLeader()-1].GetSuit()
	best, bestKey := 0, -1
	for seat, c := range tr.GetCards() {
		key := int(c.GetRank())
		if c.GetSuit() == trumpSuit {
			key += 200
		} else if c.GetSuit() == lead {
			key += 100
		}
		if key > bestKey {
			best, bestKey = seat, key
		}
	}
	return nommiev1.Seat(best + 1)
}

func (r *gameRun) inspectPlaying(own *nommiev1.GameSnapshot) {
	t := r.t
	p := own.GetPlaying()
	rd := p.GetRound()
	hs := rd.GetHandSize()
	tricks, plays := p.GetTricks(), p.GetPlays()
	firstLeader := nommiev1.Seat(int(rd.GetDealer())%4 + 1)
	// The seat left of the dealer leads the first trick; the winner of a trick
	// leads the next.
	for i, tr := range tricks {
		wantLeader := firstLeader
		if i > 0 {
			wantLeader = tricks[i-1].GetWinner()
		}
		if tr.GetLeader() != wantLeader || len(tr.GetCards()) != 4 {
			t.Errorf("trick %d led by %v with %d cards, want leader %v and four cards", i+1, tr.GetLeader(), len(tr.GetCards()), wantLeader)
			continue
		}
		if want := trickWinner(p.GetTrump(), tr); tr.GetWinner() != want {
			t.Errorf("trick %d (trump %v, led by %v, cards %v): winner %v, want %v", i+1, p.GetTrump(), tr.GetLeader(), tr.GetCards(), tr.GetWinner(), want)
		}
	}
	wantLeader := firstLeader
	if len(tricks) > 0 {
		wantLeader = tricks[len(tricks)-1].GetWinner()
	}
	if p.GetLeader() != wantLeader {
		t.Errorf("the current trick is led by %v, want %v", p.GetLeader(), wantLeader)
	}
	if want := nommiev1.Seat((int(p.GetLeader())-1+len(plays))%4 + 1); rd.GetToAct() != want {
		t.Errorf("to act is %v after %d plays led by %v, want %v", rd.GetToAct(), len(plays), p.GetLeader(), want)
	}
	won := make([]int32, 4)
	for _, tr := range tricks {
		won[tr.GetWinner()-1]++
	}
	if !slices.Equal(won, p.GetTricksWon()) {
		t.Errorf("tricks_won %v, the tricks give %v", p.GetTricksWon(), won)
	}
	for seat := range 4 {
		held := hs - int32(len(tricks))
		for j := range plays {
			if (int(p.GetLeader())-1+j)%4 == seat {
				held--
			}
		}
		if rd.GetCardsHeld()[seat] != held {
			t.Errorf("seat %d holds %d cards, want %d", seat+1, rd.GetCardsHeld()[seat], held)
		}
	}
	// What may be played: the cards of the suit led if the hand holds any,
	// otherwise the whole hand.
	hand := handOf(own)
	want := cardSet(hand)
	if len(plays) > 0 {
		lead := plays[0].GetSuit()
		follow := map[string]bool{}
		for _, c := range hand {
			if c.GetSuit() == lead {
				follow[cardText(c)] = true
			}
		}
		if len(follow) > 0 {
			want = follow
		}
	}
	if !sameCards(cardSet(p.GetPlayable()), want) || len(p.GetPlayable()) != len(want) {
		t.Errorf("playable %v, want %v (hand %v, trick %v)", cardSet(p.GetPlayable()), want, cardSet(hand), cardSet(plays))
	}
}

// everyone reads the game as each of the four players and as a spectator, and
// checks what each is shown against the others.
func (r *gameRun) everyone(actor *gamer, own *nommiev1.GameSnapshot) {
	t, tb := r.t, r.tb
	t.Helper()
	var snaps [4]*nommiev1.GameSnapshot
	for i, p := range tb.seats {
		snaps[i] = own
		if p != actor {
			snaps[i] = p.game(tb.id)
		}
	}
	spec := r.spectator.game(tb.id)
	rd := roundOf(own)
	toAct := int(rd.GetToAct()) - 1

	if spec.GetViewer().GetSeat() != 0 || spec.GetViewer().GetAwayFrom() != 0 || len(handOf(spec)) != 0 || offered(spec) != 0 {
		t.Errorf("a spectator is shown seat %v, %d cards and %d choices", spec.GetViewer().GetSeat(), len(handOf(spec)), offered(spec))
	}
	dealt := r.dealt[rd.GetNumber()]
	if dealt == nil {
		dealt = &[4]map[string]bool{}
		r.dealt[rd.GetNumber()] = dealt
	}
	seen := map[string]int{}
	for i, s := range snaps {
		if s.GetVersion() != own.GetVersion() {
			t.Errorf("seat %d reads version %d, want %d", i+1, s.GetVersion(), own.GetVersion())
		}
		if s.GetViewer().GetSeat() != nommiev1.Seat(i+1) || s.GetViewer().GetAwayFrom() != 0 {
			t.Errorf("player %d views from %v", i+1, s.GetViewer())
		}
		hand := handOf(s)
		if int32(len(hand)) != rd.GetCardsHeld()[i] {
			t.Errorf("seat %d is shown %d cards, cards_held says %d", i+1, len(hand), rd.GetCardsHeld()[i])
		}
		set := cardSet(hand)
		if len(set) != len(hand) {
			t.Errorf("seat %d is shown a card twice: %v", i+1, hand)
		}
		for k := range set {
			seen[k]++
		}
		if dealt[i] == nil {
			if int32(len(hand)) != rd.GetHandSize() {
				t.Errorf("round %d: seat %d first shows %d cards, want the whole hand of %d", rd.GetNumber(), i+1, len(hand), rd.GetHandSize())
			}
			dealt[i] = set
		}
		for k := range set {
			if !dealt[i][k] {
				t.Errorf("round %d: seat %d now holds %s, which it was not dealt", rd.GetNumber(), i+1, k)
			}
		}
		if (offered(s) > 0) != (i == toAct) {
			t.Errorf("seat %d is offered %d choices, but seat %d is to act", i+1, offered(s), toAct+1)
		}
		if !proto.Equal(publicPart(s), publicPart(spec)) {
			t.Errorf("seat %d and a spectator are shown different public state:\n%v\n%v", i+1, publicPart(s), publicPart(spec))
		}
	}
	for card, n := range seen {
		if n > 1 {
			t.Errorf("card %s is shown in %d hands", card, n)
		}
	}
	if p := own.GetPlaying(); p != nil {
		onTable := cardSet(p.GetPlays())
		for i, tr := range p.GetTricks() {
			for seat, c := range tr.GetCards() {
				onTable[cardText(c)] = true
				if !dealt[seat][cardText(c)] {
					t.Errorf("trick %d: seat %d played %s, which it was not dealt", i+1, seat+1, cardText(c))
				}
			}
		}
		for j, c := range p.GetPlays() {
			if seat := (int(p.GetLeader()) - 1 + j) % 4; !dealt[seat][cardText(c)] {
				t.Errorf("seat %d played %s, which it was not dealt", seat+1, cardText(c))
			}
		}
		for card := range seen {
			if onTable[card] {
				t.Errorf("card %s was played and is still in a hand", card)
			}
		}
	}
}

// publicPart is what every viewer of a game is shown alike.
func publicPart(s *nommiev1.GameSnapshot) *nommiev1.GameSnapshot {
	c, ok := proto.Clone(s).(*nommiev1.GameSnapshot)
	if !ok {
		return nil
	}
	c.Viewer = nil
	if rd := roundOf(c); rd != nil {
		rd.Hand = nil
	}
	if b := c.GetBidding(); b != nil {
		b.Options = nil
	}
	if ts := c.GetTrumpSelection(); ts != nil {
		ts.Choices = nil
	}
	if p := c.GetPlaying(); p != nil {
		p.Playable = nil
	}
	return c
}

// ---- refusals met on the way, each once ----

// once is true the first time it is asked about a key.
func (r *gameRun) once(key string) bool {
	if r.probed[key] {
		return false
	}
	r.probed[key] = true
	return true
}

func (r *gameRun) probes(actor *gamer, own *nommiev1.GameSnapshot) {
	switch {
	case own.GetBidding() != nil:
		r.probeBidding(actor, own)
	case own.GetTrumpSelection() != nil:
		r.probeTrump(actor, own)
	case own.GetPlaying() != nil:
		r.probePlaying(actor, own)
	}
}

// nextTo returns the person seated after the one to act.
func (r *gameRun) nextTo(own *nommiev1.GameSnapshot) (*gamer, *nommiev1.GameSnapshot) {
	next := r.tb.seats[int(roundOf(own).GetToAct())%4]
	return next, next.game(r.tb.id)
}

// bidParams checks a refusal for a bid and returns its parameters.
func (r *gameRun) bidRefused(err error, reason nommiev1.BidReason, bid int32) map[string]string {
	r.t.Helper()
	got := refusedWith(r.t, err, connect.CodeFailedPrecondition, nommiev1.ErrorCode_ERROR_CODE_BID_NOT_ALLOWED)
	if got["reason"] != reason.String() || got["bid"] != strconv.Itoa(int(bid)) {
		r.t.Errorf("bid refusal parameters %v, want reason %v and bid %d", got, reason, bid)
	}
	for _, key := range []string{"min", "max"} {
		if _, err := strconv.Atoi(got[key]); err != nil {
			r.t.Errorf("parameter %s is %q, want a number", key, got[key])
		}
	}
	return got
}

func (r *gameRun) probeBidding(actor *gamer, own *nommiev1.GameSnapshot) {
	t, tb := r.t, r.tb
	c := tb.g.client
	b := own.GetBidding()
	rd := b.GetRound()
	hs := rd.GetHandSize()
	version := own.GetVersion()
	bid := func(p *gamer, tricks int32) error {
		_, err := gcall(p, c.Bid, &nommiev1.BidRequest{GameId: tb.id, Version: version, Tricks: proto.Int32(tricks)})
		return err
	}
	if len(b.GetBids()) == 0 && rd.GetNumber() == 1 && r.once("first bidding step") {
		// A bid above the hand size, and one below 0, are out of range.
		for _, tricks := range []int32{hs + 1, -1} {
			got := r.bidRefused(bid(actor, tricks), nommiev1.BidReason_BID_REASON_OUT_OF_RANGE, tricks)
			if got["min"] != "0" || got["max"] != strconv.Itoa(int(hs)) {
				t.Errorf("an out-of-range bid of %d in a hand of %d: min %q max %q, want 0 and %d", tricks, hs, got["min"], got["max"], hs)
			}
		}
		// Moves of the wrong kind for the phase.
		_, err := gcall(actor, c.ChooseTrump, &nommiev1.ChooseTrumpRequest{GameId: tb.id, Version: version, Trump: nommiev1.Trump_TRUMP_NONE})
		refused(t, err, wantRule(nommiev1.ErrorCode_ERROR_CODE_PHASE_MISMATCH,
			"expected", nommiev1.Phase_PHASE_TRUMP_SELECTION.String(), "actual", nommiev1.Phase_PHASE_BIDDING.String()))
		_, err = gcall(actor, c.PlayCard, &nommiev1.PlayCardRequest{GameId: tb.id, Version: version,
			Card: &nommiev1.Card{Rank: nommiev1.Rank_RANK_ACE, Suit: nommiev1.Suit_SUIT_SPADES}})
		refused(t, err, wantRule(nommiev1.ErrorCode_ERROR_CODE_PHASE_MISMATCH,
			"expected", nommiev1.Phase_PHASE_PLAYING.String(), "actual", nommiev1.Phase_PHASE_BIDDING.String()))
		// Someone else's turn.
		other, _ := r.nextTo(own)
		refused(t, bid(other, 0), wantRule(nommiev1.ErrorCode_ERROR_CODE_OUT_OF_TURN, "to_act", seatNumber(rd.GetToAct())))
		// The table changes only before the start.
		_, err = gcall(r.spectator, c.JoinGame, &nommiev1.JoinGameRequest{GameId: tb.id, Version: version})
		refused(t, err, wantRule(nommiev1.ErrorCode_ERROR_CODE_NOT_IN_PREGAME, "phase", nommiev1.Phase_PHASE_BIDDING.String()))
		_, err = gcall(tb.seats[0], c.AddAI, &nommiev1.AddAIRequest{GameId: tb.id, Version: version,
			Personality: pRandom, Difficulty: nommiev1.AiDifficulty_AI_DIFFICULTY_STRONG})
		refused(t, err, wantRule(nommiev1.ErrorCode_ERROR_CODE_NOT_IN_PREGAME, "phase", nommiev1.Phase_PHASE_BIDDING.String()))
		actor.unchanged(tb.id, own)
	}
	// The dealer may not make the bids add up to the hand size.
	if len(b.GetBids()) == 3 && r.once("dealer sum") {
		sum := int32(0)
		for _, sb := range b.GetBids() {
			sum += sb.GetTricks()
		}
		zeroLimited := b.GetOptions()[0].GetRefused() == nommiev1.BidReason_BID_REASON_ZERO_LIMIT
		if need := hs - sum; need >= 0 && need <= hs && (need != 0 || !zeroLimited) {
			r.bidRefused(bid(actor, need), nommiev1.BidReason_BID_REASON_DEALER_SUM, need)
			actor.unchanged(tb.id, own)
		} else {
			delete(r.probed, "dealer sum")
		}
	}
	// After three rounds of 0 a bid of 0 is refused.
	if rd.GetNumber() == 4 && len(b.GetBids()) == 0 && r.once("zero limit") {
		r.bidRefused(bid(actor, 0), nommiev1.BidReason_BID_REASON_ZERO_LIMIT, 0)
		actor.unchanged(tb.id, own)
	}
}

func (r *gameRun) probeTrump(actor *gamer, own *nommiev1.GameSnapshot) {
	t, tb := r.t, r.tb
	c := tb.g.client
	version := own.GetVersion()
	if !r.once("trump selection") {
		return
	}
	other, _ := r.nextTo(own)
	_, err := gcall(other, c.ChooseTrump, &nommiev1.ChooseTrumpRequest{GameId: tb.id, Version: version, Trump: nommiev1.Trump_TRUMP_NONE})
	refused(t, err, wantRule(nommiev1.ErrorCode_ERROR_CODE_OUT_OF_TURN, "to_act", seatNumber(roundOf(own).GetToAct())))
	_, err = gcall(actor, c.Bid, &nommiev1.BidRequest{GameId: tb.id, Version: version, Tricks: proto.Int32(0)})
	refused(t, err, wantRule(nommiev1.ErrorCode_ERROR_CODE_PHASE_MISMATCH,
		"expected", nommiev1.Phase_PHASE_BIDDING.String(), "actual", nommiev1.Phase_PHASE_TRUMP_SELECTION.String()))
	_, err = gcall(actor, c.PlayCard, &nommiev1.PlayCardRequest{GameId: tb.id, Version: version,
		Card: &nommiev1.Card{Rank: nommiev1.Rank_RANK_TWO, Suit: nommiev1.Suit_SUIT_CLUBS}})
	refused(t, err, wantRule(nommiev1.ErrorCode_ERROR_CODE_PHASE_MISMATCH,
		"expected", nommiev1.Phase_PHASE_PLAYING.String(), "actual", nommiev1.Phase_PHASE_TRUMP_SELECTION.String()))
	actor.unchanged(tb.id, own)
}

func (r *gameRun) probePlaying(actor *gamer, own *nommiev1.GameSnapshot) {
	t, tb := r.t, r.tb
	c := tb.g.client
	p := own.GetPlaying()
	version := own.GetVersion()
	hand := handOf(own)
	play := func(who *gamer, card *nommiev1.Card) error {
		_, err := gcall(who, c.PlayCard, &nommiev1.PlayCardRequest{GameId: tb.id, Version: version, Card: card})
		return err
	}
	if len(p.GetTricks()) == 0 && len(p.GetPlays()) == 0 && r.once("first card") {
		// A card the leader does not hold: the first of the deck that is not
		// in the hand.
		held := cardSet(hand)
		var absent *nommiev1.Card
		for suit := nommiev1.Suit_SUIT_CLUBS; suit <= nommiev1.Suit_SUIT_SPADES && absent == nil; suit++ {
			for rank := nommiev1.Rank_RANK_TWO; rank <= nommiev1.Rank_RANK_ACE && absent == nil; rank++ {
				if card := (&nommiev1.Card{Rank: rank, Suit: suit}); !held[cardText(card)] {
					absent = card
				}
			}
		}
		refused(t, play(actor, absent), wantRule(nommiev1.ErrorCode_ERROR_CODE_CARD_NOT_IN_HAND, "card", cardText(absent)))
		other, otherSnap := r.nextTo(own)
		refused(t, play(other, handOf(otherSnap)[0]), wantRule(nommiev1.ErrorCode_ERROR_CODE_OUT_OF_TURN, "to_act", seatNumber(roundOf(own).GetToAct())))
		_, err := gcall(actor, c.Bid, &nommiev1.BidRequest{GameId: tb.id, Version: version, Tricks: proto.Int32(0)})
		refused(t, err, wantRule(nommiev1.ErrorCode_ERROR_CODE_PHASE_MISMATCH,
			"expected", nommiev1.Phase_PHASE_BIDDING.String(), "actual", nommiev1.Phase_PHASE_PLAYING.String()))
		_, err = gcall(actor, c.ChooseTrump, &nommiev1.ChooseTrumpRequest{GameId: tb.id, Version: version, Trump: nommiev1.Trump_TRUMP_NONE})
		refused(t, err, wantRule(nommiev1.ErrorCode_ERROR_CODE_PHASE_MISMATCH,
			"expected", nommiev1.Phase_PHASE_TRUMP_SELECTION.String(), "actual", nommiev1.Phase_PHASE_PLAYING.String()))
		_, err = gcall(r.spectator, c.JoinGame, &nommiev1.JoinGameRequest{GameId: tb.id, Version: version})
		refused(t, err, wantRule(nommiev1.ErrorCode_ERROR_CODE_NOT_IN_PREGAME, "phase", nommiev1.Phase_PHASE_PLAYING.String()))
		actor.unchanged(tb.id, own)
	}
	if len(p.GetPlays()) > 0 {
		lead := p.GetPlays()[0].GetSuit()
		// A card on the table is in nobody's hand.
		if r.once("card on the table") {
			refused(t, play(actor, p.GetPlays()[0]), wantRule(nommiev1.ErrorCode_ERROR_CODE_CARD_NOT_IN_HAND, "card", cardText(p.GetPlays()[0])))
			actor.unchanged(tb.id, own)
		}
		// A hand that holds the suit led and another suit must follow suit.
		var offSuit *nommiev1.Card
		follows := false
		for _, card := range hand {
			if card.GetSuit() == lead {
				follows = true
			} else if offSuit == nil {
				offSuit = card
			}
		}
		if follows && offSuit != nil && r.once("must follow suit") {
			refused(t, play(actor, offSuit), wantRule(nommiev1.ErrorCode_ERROR_CODE_MUST_FOLLOW_SUIT, "suit", lead.String()))
			actor.unchanged(tb.id, own)
		}
	}
}

// ---- checks after a move ----

func (r *gameRun) effect(own *nommiev1.GameSnapshot, picked chosen, post *nommiev1.GameSnapshot) {
	t := r.t
	t.Helper()
	if picked.version != own.GetVersion()+1 || post.GetVersion() != picked.version {
		t.Fatalf("move %d: version was %d, the call answered %d, GetGame then reported %d", r.moves, own.GetVersion(), picked.version, post.GetVersion())
	}
	seat := own.GetViewer().GetSeat()
	rd := roundOf(own)
	switch {
	case own.GetBidding() != nil:
		before := own.GetBidding().GetBids()
		if nb := post.GetBidding(); nb != nil {
			bids := nb.GetBids()
			if len(bids) != len(before)+1 || bids[len(bids)-1].GetSeat() != seat || bids[len(bids)-1].GetTricks() != picked.tricks {
				t.Errorf("after seat %v bid %d the bids are %v", seat, picked.tricks, bids)
			}
		} else if ts := post.GetTrumpSelection(); ts != nil {
			if len(before) != 3 || ts.GetBids()[seat-1] != picked.tricks {
				t.Errorf("after the fourth bid, %d of seat %v, the bids are %v", picked.tricks, seat, ts.GetBids())
			}
		} else {
			t.Errorf("after a bid the game is in %v", phaseOf(post))
		}
	case own.GetTrumpSelection() != nil:
		pl := post.GetPlaying()
		if pl == nil || pl.GetTrump() != picked.trump || len(pl.GetPlays()) != 0 || len(pl.GetTricks()) != 0 ||
			pl.GetLeader() != nommiev1.Seat(int(rd.GetDealer())%4+1) {
			t.Errorf("after trump %v was chosen the game is %v", picked.trump, post)
		}
	case own.GetPlaying() != nil:
		r.playEffect(own, picked, post)
	}
}

func (r *gameRun) playEffect(own *nommiev1.GameSnapshot, picked chosen, post *nommiev1.GameSnapshot) {
	t := r.t
	t.Helper()
	pre := own.GetPlaying()
	rd := roundOf(own)
	seat := own.GetViewer().GetSeat()
	text := cardText(picked.card)
	lastOfRound := len(pre.GetPlays()) == 3 && int32(len(pre.GetTricks())+1) == rd.GetHandSize()
	switch {
	case lastOfRound:
		before := len(pre.GetGame().GetCompleted())
		if last := pre.GetGame().GetLastTrick(); before == 0 && last != nil {
			t.Errorf("last_trick is set before any round is completed: %v", last)
		}
		want := &nommiev1.Trick{Leader: pre.GetLeader(), Cards: make([]*nommiev1.Card, 4)}
		for k, card := range append(slices.Clone(pre.GetPlays()), picked.card) {
			want.Cards[(int(pre.GetLeader())-1+k)%4] = card
		}
		want.Winner = trickWinner(pre.GetTrump(), want)
		if got := progressOf(post).GetLastTrick(); !proto.Equal(got, want) {
			t.Errorf("after round %d last_trick is %v, want %v", rd.GetNumber(), got, want)
		}
		if rd.GetNumber() == 26 {
			if post.GetFinished() == nil || len(progressOf(post).GetCompleted()) != before+1 {
				t.Errorf("after the last card of the last round the game is %v", phaseOf(post))
			}
			return
		}
		nb := post.GetBidding()
		if nb == nil || len(nb.GetGame().GetCompleted()) != before+1 || nb.GetRound().GetNumber() != rd.GetNumber()+1 ||
			nb.GetRound().GetDealer() != nommiev1.Seat(int(rd.GetDealer())%4+1) || len(nb.GetBids()) != 0 {
			t.Errorf("after the last card of round %d the game is %v, want bidding in the next round, dealt by the next seat", rd.GetNumber(), post)
		}
	case len(pre.GetPlays()) == 3:
		np := post.GetPlaying()
		if np == nil || len(np.GetTricks()) != len(pre.GetTricks())+1 || len(np.GetPlays()) != 0 {
			t.Errorf("after the fourth card the game is %v, want the trick completed", post)
			return
		}
		done := np.GetTricks()[len(np.GetTricks())-1]
		if cardText(done.GetCards()[seat-1]) != text || np.GetLeader() != done.GetWinner() || roundOf(post).GetToAct() != done.GetWinner() {
			t.Errorf("the completed trick is %v: seat %v played %s, and its winner should lead", done, seat, text)
		}
	default:
		np := post.GetPlaying()
		if np == nil || len(np.GetPlays()) != len(pre.GetPlays())+1 || cardText(np.GetPlays()[len(np.GetPlays())-1]) != text {
			t.Errorf("after %s was played the trick holds %v", text, np.GetPlays())
			return
		}
		if hand := handOf(post); len(hand) != len(handOf(own))-1 || cardSet(hand)[text] {
			t.Errorf("after playing %s the hand is %v", text, hand)
		}
	}
}

// ---- checks of the finished game ----

func (r *gameRun) finished(fin *nommiev1.GameSnapshot) {
	t, tb := r.t, r.tb
	c := tb.g.client
	// Every refusal the game was to meet on the way was met.
	for _, key := range []string{
		"first bidding step", "dealer sum", "zero limit", "trump selection",
		"first card", "card on the table", "must follow suit",
	} {
		if !r.probed[key] {
			t.Errorf("the game never reached the situation %q", key)
		}
	}
	done := fin.GetFinished()
	completed := done.GetGame().GetCompleted()
	if len(completed) != 26 {
		t.Fatalf("a finished game has %d completed rounds, want 26", len(completed))
	}
	totals := make([]int32, 4)
	zeros := make([]int, 4)
	for i, res := range completed {
		hs := gameHandSizes[i]
		if i > 0 && res.GetDealer() != nommiev1.Seat(int(completed[i-1].GetDealer())%4+1) {
			t.Errorf("round %d was dealt by %v after %v: the deal rotates clockwise", i+1, res.GetDealer(), completed[i-1].GetDealer())
		}
		if len(res.GetBids()) != 4 || len(res.GetTricks()) != 4 || len(res.GetScores()) != 4 || len(res.GetMade()) != 4 {
			t.Fatalf("round %d: lists of %d, %d, %d and %d entries, want four each", i+1,
				len(res.GetBids()), len(res.GetTricks()), len(res.GetScores()), len(res.GetMade()))
		}
		if res.GetHandSize() != hs {
			t.Errorf("round %d has hand size %d, want %d", i+1, res.GetHandSize(), hs)
		}
		if want := nommiev1.Seat(winnerOf(res.GetDealer(), res.GetBids()) + 1); res.GetTrumpChooser() != want {
			t.Errorf("round %d: the trump was chosen by %v, want %v", i+1, res.GetTrumpChooser(), want)
		}
		var bidSum, trickSum int32
		for seat := range 4 {
			bid, tricks := res.GetBids()[seat], res.GetTricks()[seat]
			bidSum += bid
			trickSum += tricks
			want := tricks
			if bid == tricks {
				want += 10
			}
			if res.GetScores()[seat] != want {
				t.Errorf("round %d, seat %d: bid %d, won %d, scored %d, want %d", i+1, seat+1, bid, tricks, res.GetScores()[seat], want)
			}
			if res.GetMade()[seat] != (bid == tricks) {
				t.Errorf("round %d, seat %d: bid %d, won %d, made is %t", i+1, seat+1, bid, tricks, res.GetMade()[seat])
			}
			totals[seat] += res.GetScores()[seat]
			if bid == 0 {
				zeros[seat]++
				if zeros[seat] > 3 {
					t.Errorf("seat %d bid 0 in %d rounds in a row", seat+1, zeros[seat])
				}
			} else {
				zeros[seat] = 0
			}
		}
		if trickSum != hs {
			t.Errorf("round %d: %d tricks were won, want %d", i+1, trickSum, hs)
		}
		if bidSum == hs {
			t.Errorf("round %d: the bids add up to the hand size %d", i+1, hs)
		}
		if res.GetTrump() == nommiev1.Trump_TRUMP_UNSPECIFIED {
			t.Errorf("round %d has no trump", i+1)
		}
	}
	if !slices.Equal(done.GetGame().GetTotals(), totals) {
		t.Errorf("totals %v, the rounds give %v", done.GetGame().GetTotals(), totals)
	}
	best := slices.Max(totals)
	var winners []nommiev1.Seat
	for seat, total := range totals {
		if total == best {
			winners = append(winners, nommiev1.Seat(seat+1))
		}
	}
	if !slices.Equal(done.GetWinners(), winners) {
		t.Errorf("winners %v with totals %v, want %v", done.GetWinners(), totals, winners)
	}

	// Everyone is shown the same finished game, and no hand.
	spec := r.spectator.game(tb.id)
	for i, p := range tb.seats {
		s := p.game(tb.id)
		if s.GetFinished() == nil || s.GetViewer().GetSeat() != nommiev1.Seat(i+1) || roundOf(s) != nil {
			t.Errorf("seat %d is shown %v", i+1, s)
		}
		if !proto.Equal(publicPart(s), publicPart(spec)) {
			t.Errorf("seat %d and a spectator are shown different finished games", i+1)
		}
	}

	// A finished game is read-only: nobody leaves or returns, and the host
	// does not delete it.
	over := wantRule(nommiev1.ErrorCode_ERROR_CODE_GAME_OVER)
	version := fin.GetVersion()
	fin = tb.seats[0].game(tb.id)
	_, err := gcall(tb.seats[1], c.LeaveGame, &nommiev1.LeaveGameRequest{GameId: tb.id, Version: version})
	refused(t, err, over)
	_, err = gcall(tb.seats[1], c.TakeSeatBack, &nommiev1.TakeSeatBackRequest{GameId: tb.id, Version: version})
	refused(t, err, over)
	_, err = gcall(tb.seats[0], c.DeleteGame, &nommiev1.DeleteGameRequest{GameId: tb.id, Version: version})
	refused(t, err, over)
	// Everyone who asks to delete it is told the same: a player who is not the
	// host, and someone with no seat.
	_, err = gcall(tb.seats[2], c.DeleteGame, &nommiev1.DeleteGameRequest{GameId: tb.id, Version: version})
	refused(t, err, over)
	_, err = gcall(r.spectator, c.DeleteGame, &nommiev1.DeleteGameRequest{GameId: tb.id, Version: version})
	refused(t, err, over)
	tb.seats[0].unchanged(tb.id, fin)
}
