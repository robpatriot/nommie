package ai

// Settings holds everything that can be varied in the rule player: a switch
// for each piece of reasoning whose worth is in doubt, so that it can be
// measured with and without it, every number the reasoning uses, and the
// fields of a measuring probe. No number is written into the logic itself.
// No reasoning is in doubt at present, so there is no switch.
//
// The numbers are starting values chosen by judgement. They are meant to be
// replaced by values measured in games.
type Settings struct {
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
	// BidPressure is how strongly the bids already made scale a hand's
	// worth, since a table that has bid high leaves fewer tricks to win: the
	// fraction of its worth lost when the earlier bids claim one whole hand
	// more than their share. MinBidScale and MaxBidScale bound the result.
	BidPressure float64
	MinBidScale float64
	MaxBidScale float64

	// The probe fields are a measuring instrument, not reasoning: they move
	// the bid the player has chosen by a whole number of tricks, so that the
	// same hands can be scored bid higher or lower with nothing else
	// changed. The choice of trump and the play then follow the bid made.
	// At their defaults the player is unchanged.
	//
	// LeadBidShift moves a bid that no earlier bid equals or exceeds, one
	// that would win the choice of trump if nobody later bids higher.
	// FollowBidShift moves every other bid. Which applies is judged by the
	// bid chosen before it is moved. A moved bid that is not legal is not
	// made, and the chosen bid stands.
	LeadBidShift   int
	FollowBidShift int
	// ShiftMinHand and ShiftMaxHand bound, inclusive, the hand sizes at
	// which a bid is moved.
	ShiftMinHand int
	ShiftMaxHand int
}

// DefaultSettings returns the rule player as it plays by default.
func DefaultSettings() Settings {
	return Settings{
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

		ShiftMinHand: 2,
		ShiftMaxHand: 13,
	}
}
