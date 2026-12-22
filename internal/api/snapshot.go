package api

import (
	"slices"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/gameservice"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/storage"
)

// snapshot returns a view of a game as the API sends it. It copies what the
// engine's view holds and works nothing out: what a viewer may see, and what
// they may do, is the engine's to say. The exceptions are the AI players on
// offer, their names, and which seats hold one that is no longer offered,
// which are the AI package's to say.
func snapshot(id storage.GameID, viewed gameservice.Viewed) *nommiev1.GameSnapshot {
	names := viewed.Names
	snap := &nommiev1.GameSnapshot{GameId: int64(id), Name: viewed.Name, Version: viewed.Version}
	switch v := viewed.View.(type) {
	case engine.PregameView:
		snap.Viewer = viewerToWire(v.Viewer)
		pregame := &nommiev1.PregameState{
			HostUserId:       int64(v.Host),
			FreeSeats:        marked(v.Start.Free),
			NotReadySeats:    marked(v.Start.NotReady),
			ViewerIsHost:     v.ViewerIsHost,
			Join:             joinOptionToWire(v.Join),
			LeaveDeletesGame: v.LeaveDeletesGame,
			UnofferedAiSeats: unoffered(v.Seats),
			OfferedAi:        offeredToWire(),
		}
		for seat, occupant := range v.Seats {
			pregame.Seats = append(pregame.Seats, &nommiev1.PregameSeat{
				Occupant: occupantToWire(occupant, names),
				Ready:    v.Ready[seat],
			})
		}
		snap.State = &nommiev1.GameSnapshot_Pregame{Pregame: pregame}
	case engine.BiddingView:
		snap.Viewer = viewerToWire(v.Viewer)
		bidding := &nommiev1.BiddingState{Game: progress(v.GameView, names), Round: round(v.RoundView)}
		for _, bid := range v.Bids {
			bidding.Bids = append(bidding.Bids, &nommiev1.SeatBid{Seat: seatToWire(bid.Seat), Tricks: int32(bid.Tricks)})
		}
		for _, option := range v.Options {
			bidding.Options = append(bidding.Options, &nommiev1.BidOption{
				Tricks:  int32(option.Tricks),
				Refused: bidReasonToWire(option.Reason),
			})
		}
		snap.State = &nommiev1.GameSnapshot_Bidding{Bidding: bidding}
	case engine.TrumpSelectionView:
		snap.Viewer = viewerToWire(v.Viewer)
		selection := &nommiev1.TrumpSelectionState{
			Game:  progress(v.GameView, names),
			Round: round(v.RoundView),
			Bids:  bySeat(v.Bids),
		}
		for _, trump := range v.Choices {
			selection.Choices = append(selection.Choices, trumpToWire(trump))
		}
		snap.State = &nommiev1.GameSnapshot_TrumpSelection{TrumpSelection: selection}
	case engine.PlayingView:
		snap.Viewer = viewerToWire(v.Viewer)
		playing := &nommiev1.PlayingState{
			Game:      progress(v.GameView, names),
			Round:     round(v.RoundView),
			Bids:      bySeat(v.Bids),
			Trump:     trumpToWire(v.Trump),
			TricksWon: bySeat(v.TricksWon),
			Leader:    seatToWire(v.Leader),
			Plays:     cardsToWire(v.Plays),
			Playable:  cardsToWire(v.Playable),
		}
		for _, trick := range v.Tricks {
			playing.Tricks = append(playing.Tricks, trickToWire(trick))
		}
		snap.State = &nommiev1.GameSnapshot_Playing{Playing: playing}
	case engine.FinishedView:
		snap.Viewer = viewerToWire(v.Viewer)
		snap.State = &nommiev1.GameSnapshot_Finished{Finished: &nommiev1.FinishedState{
			Game:    progress(v.GameView, names),
			Winners: seatsToWire(v.Winners),
		}}
	case engine.AbandonedView:
		snap.Viewer = viewerToWire(v.Viewer)
		abandoned := &nommiev1.AbandonedState{}
		for _, occupant := range v.Seats {
			abandoned.Seats = append(abandoned.Seats, occupantToWire(occupant, names))
		}
		snap.State = &nommiev1.GameSnapshot_Abandoned{Abandoned: abandoned}
	}
	return snap
}

func viewerToWire(viewer engine.Viewer) *nommiev1.Viewer {
	wire := &nommiev1.Viewer{}
	if seat, ok := viewer.Seat(); ok {
		wire.Seat = seatToWire(seat)
	}
	if seat, ok := viewer.AwayFrom(); ok {
		wire.AwayFrom = seatToWire(seat)
	}
	return wire
}

// unoffered returns the seats that hold an AI player the AI package no longer
// offers, which stop the game from starting.
func unoffered(seats [engine.Seats]engine.Occupant) []nommiev1.Seat {
	var marks [engine.Seats]bool
	for seat, occupant := range seats {
		if a, ok := occupant.(engine.AI); ok {
			marks[seat] = !ai.Offers(a.Personality, a.Difficulty)
		}
	}
	return marked(marks)
}

func offeredToWire() []*nommiev1.AiOffer {
	var wire []*nommiev1.AiOffer
	for _, offer := range ai.Offered() {
		entry := &nommiev1.AiOffer{Personality: offer.Personality, Name: offer.Name}
		for _, difficulty := range offer.Difficulties {
			entry.Difficulties = append(entry.Difficulties, difficultyToWire(difficulty))
		}
		wire = append(wire, entry)
	}
	return wire
}

func occupantToWire(occupant engine.Occupant, names map[engine.PlayerID]string) *nommiev1.Occupant {
	switch o := occupant.(type) {
	case engine.Human:
		return &nommiev1.Occupant{Kind: &nommiev1.Occupant_Human{Human: humanToWire(o, names)}}
	case engine.AI:
		// A label that is no longer a personality has no name, and is sent
		// as stored.
		name, _ := ai.Name(o.Personality)
		player := &nommiev1.AiPlayer{
			Personality: o.Personality,
			Name:        name,
			DisplayName: o.Name,
			Difficulty:  difficultyToWire(o.Difficulty),
			Version:     &nommiev1.AiVersion{Major: int32(o.Version.Major), Minor: int32(o.Version.Minor)},
		}
		if o.Original.Player != 0 {
			player.Original = humanToWire(o.Original, names)
		}
		return &nommiev1.Occupant{Kind: &nommiev1.Occupant_Ai{Ai: player}}
	}
	// A free seat.
	return &nommiev1.Occupant{}
}

func humanToWire(human engine.Human, names map[engine.PlayerID]string) *nommiev1.HumanPlayer {
	return &nommiev1.HumanPlayer{UserId: int64(human.Player), DisplayName: names[human.Player]}
}

func progress(game engine.GameView, names map[engine.PlayerID]string) *nommiev1.GameProgress {
	wire := &nommiev1.GameProgress{
		HostUserId:      int64(game.Host),
		Totals:          bySeat(game.Totals),
		CanTakeSeatBack: game.CanTakeSeatBack,
		LeaveEndsGame:   game.LeaveEndsGame,
	}
	if game.LastTrick != nil {
		wire.LastTrick = trickToWire(*game.LastTrick)
	}
	for _, occupant := range game.Seats {
		wire.Seats = append(wire.Seats, occupantToWire(occupant, names))
	}
	for _, result := range game.Completed {
		wire.Completed = append(wire.Completed, &nommiev1.RoundResult{
			Dealer:       seatToWire(result.Dealer),
			Bids:         bySeat(result.Bids),
			Trump:        trumpToWire(result.Trump),
			Tricks:       bySeat(result.Tricks),
			Scores:       bySeat(result.Scores),
			HandSize:     int32(result.HandSize),
			TrumpChooser: seatToWire(result.TrumpChooser),
			Made:         slices.Clone(result.Made[:]),
		})
	}
	return wire
}

func trickToWire(trick engine.Trick) *nommiev1.Trick {
	return &nommiev1.Trick{
		Leader: seatToWire(trick.Leader),
		Cards:  cardsToWire(trick.Cards[:]),
		Winner: seatToWire(trick.Winner),
	}
}

func round(r engine.RoundView) *nommiev1.RoundState {
	return &nommiev1.RoundState{
		Number:    int32(r.Number),
		Dealer:    seatToWire(r.Dealer),
		HandSize:  int32(r.HandSize),
		ToAct:     seatToWire(r.ToAct),
		CardsHeld: bySeat(r.CardsHeld),
		Hand:      cardsToWire(r.Hand),
	}
}
