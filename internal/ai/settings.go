package ai

// Settings holds everything that can be varied in the rule player: a switch
// for each piece of reasoning whose worth is in doubt, so that it can be
// measured with and without it, and every number the reasoning uses. No
// number is written into the logic itself. No reasoning is in doubt at
// present, so there is no switch.
//
// The numbers are starting values chosen by judgement. They are meant to be
// replaced by values measured in games.
type Settings struct {
	// LaterRoundDiscount is how much a card is worth for each higher card an
	// opponent holds that must be played before it can win.
	LaterRoundDiscount float64
	// TrumpLaterDiscount is LaterRoundDiscount for a trump, which is harder
	// to force out and has the whole round to wait.
	TrumpLaterDiscount float64
	// SuitLedChance is the chance that any one trick is led in a given side
	// suit. A side-suit card can win only a trick led in its suit.
	SuitLedChance float64
	// RuffVoid is the chance that a trump wins when it trumps a side suit
	// the hand holds none of, or has run out of.
	RuffVoid float64
	// SideLength is how far a long side suit's small cards are trusted to
	// win once the higher ones have gone, when there is a trump suit.
	SideLength float64

	// FollowDiscount scales a hand's worth when another player chooses
	// trump, since that player chooses the suit that suits it.
	FollowDiscount float64
	// NoTrumpsChance is the chance that another player who wins the bidding
	// chooses no trumps.
	NoTrumpsChance float64
	// BidPressure is how strongly the bids already made scale a hand's
	// worth, since a table that has bid high leaves fewer tricks to win: the
	// fraction of its worth lost when the earlier bids claim one whole hand
	// more than their share. MinBidScale and MaxBidScale bound the result.
	BidPressure float64
	MinBidScale float64
	MaxBidScale float64
}

// DefaultSettings returns the rule player as it plays by default.
func DefaultSettings() Settings {
	return Settings{
		LaterRoundDiscount: 0.6,
		TrumpLaterDiscount: 0.8,
		SuitLedChance:      0.25,
		RuffVoid:           0.6,
		SideLength:         0.3,

		FollowDiscount: 0.85,
		NoTrumpsChance: 0.1,
		BidPressure:    0.5,
		MinBidScale:    0.6,
		MaxBidScale:    1.3,
	}
}
