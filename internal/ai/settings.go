package ai

// Settings holds everything that can be varied in the rule player: a switch
// for each piece of reasoning, so that it can be measured with and without
// it, and every number the reasoning uses. No number is written into the
// logic itself.
//
// The numbers are starting values chosen by judgement. They are meant to be
// replaced by values measured in games.
type Settings struct {
	// ReadBids scales the worth of a hand by how much the bids already made
	// claim: a table that has bid high leaves fewer tricks to win.
	ReadBids bool
	// OverbidChance weighs, for each bid that would lead the bidding, the
	// chance that a later bidder goes higher and takes the choice of trump.
	// Without it a bid that leads so far is assumed to keep the choice.
	OverbidChance bool
	// ReadNeeds judges how likely each opponent is to take a trick it could
	// take by whether it still needs tricks for its bid. Without it every
	// opponent is assumed to take whatever it can.
	ReadNeeds bool
	// AnticipateLost treats a bid as lost as soon as the hand holds more
	// certain trump winners than the bid has room for, before the count of
	// tricks proves it.
	AnticipateLost bool
	// SpoilWhenLost changes the aim once the player's own bid is lost: it
	// plays so that as few opponents as possible make theirs, counting every
	// opponent alike. Without it the player takes every trick it can, for
	// the points.
	SpoilWhenLost bool

	// LaterRoundDiscount is how much a card is worth for each higher card an
	// opponent holds that must be played before it can win.
	LaterRoundDiscount float64
	// SuitLedChance is the chance that any one trick is led in a given side
	// suit. A side-suit card can win only a trick led in its suit.
	SuitLedChance float64
	// RuffVoid and RuffSingleton are the chances that a low trump wins by
	// trumping a side suit the hand holds none of, or one card of.
	RuffVoid      float64
	RuffSingleton float64
	// SideLength is how far a long side suit's small cards are trusted to
	// win once the higher ones have gone, when there is a trump suit.
	SideLength float64

	// FollowDiscount scales a hand's worth when another player chooses
	// trump, since that player chooses the suit that suits it.
	FollowDiscount float64
	// NoTrumpsChance is the chance that another player who wins the bidding
	// chooses no trumps.
	NoTrumpsChance float64
	// BidPressure is how strongly ReadBids scales a hand: the fraction of
	// its worth lost when the earlier bids claim one whole hand more than
	// their share. MinBidScale and MaxBidScale bound the result.
	BidPressure float64
	MinBidScale float64
	MaxBidScale float64
	// Alignment is the share of the unclaimed tricks that later bidders are
	// expected to bid for between them, and LaterBidFloor the least a later
	// bidder is expected to bid, as a fraction of a quarter of the hand.
	Alignment     float64
	LaterBidFloor float64

	// WillNeeding, WillOnTarget and WillOver are the chances that an
	// opponent takes a trick it is able to take when it still needs tricks,
	// has exactly its bid, or can no longer make its bid.
	WillNeeding  float64
	WillOnTarget float64
	WillOver     float64
}

// DefaultSettings returns the rule player with every piece of reasoning on.
func DefaultSettings() Settings {
	return Settings{
		ReadBids:       true,
		OverbidChance:  true,
		ReadNeeds:      true,
		AnticipateLost: true,
		SpoilWhenLost:  true,

		LaterRoundDiscount: 0.6,
		SuitLedChance:      0.25,
		RuffVoid:           0.6,
		RuffSingleton:      0.3,
		SideLength:         0.3,

		FollowDiscount: 0.85,
		NoTrumpsChance: 0.1,
		BidPressure:    0.5,
		MinBidScale:    0.6,
		MaxBidScale:    1.3,
		Alignment:      0.7,
		LaterBidFloor:  0.3,

		WillNeeding:  0.95,
		WillOnTarget: 0.15,
		WillOver:     0.8,
	}
}
