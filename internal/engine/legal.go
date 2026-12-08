package engine

// BidOption is one bid within the range for the round, with the reason it is
// refused if it is.
type BidOption struct {
	Tricks int
	Reason BidReason // zero when the bid is allowed
}

// BidOptions returns every bid from 0 to the hand size for the seat to act,
// marking those the rules refuse.
func (b Bidding) BidOptions() []BidOption {
	options := make([]BidOption, 0, b.HandSize()+1)
	for tricks := 0; tricks <= b.HandSize(); tricks++ {
		options = append(options, BidOption{Tricks: tricks, Reason: b.bidReason(tricks)})
	}
	return options
}

// LegalActions returns every move the seat to act may make. Apply accepts
// each of them from that seat and refuses every other move. It is empty
// before the game starts and when it is over.
func LegalActions(state State) []Action {
	var actions []Action
	switch s := state.(type) {
	case Bidding:
		for _, option := range s.BidOptions() {
			if option.Reason == 0 {
				actions = append(actions, Bid{Tricks: option.Tricks})
			}
		}
	case TrumpSelection:
		for _, trump := range trumps {
			actions = append(actions, ChooseTrump{Trump: trump})
		}
	case Playing:
		for _, card := range s.playable() {
			actions = append(actions, PlayCard{Card: card})
		}
	case Pregame, Finished, Abandoned:
	}
	return actions
}
