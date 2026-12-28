package api

import (
	"context"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/stats"
)

// statsService answers what the stats page shows.
type statsService struct {
	games Games
}

func (s statsService) GetStats(ctx context.Context, _ *connect.Request[nommiev1.GetStatsRequest]) (*connect.Response[nommiev1.GetStatsResponse], error) {
	player, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	games, err := s.games.PlayedGames(ctx)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(statsToWire(stats.Compute(games, player))), nil
}

func statsToWire(s stats.Stats) *nommiev1.GetStatsResponse {
	res := &nommiev1.GetStatsResponse{
		Games:         int32(s.Games),
		Rounds:        int32(s.Rounds),
		Tricks:        int32(s.Tricks),
		BidsMade:      comparedToWire(s.Made),
		Dealer:        comparedToWire(s.Dealer),
		NotDealer:     comparedToWire(s.NotDealer),
		WinningScore:  meanToWire(s.WinningScore),
		HalfwayLeader: tallyToWire(s.HalfwayLeader),
		Records: &nommiev1.StatsRecords{
			HighestScore:    recordToWire(s.HighestScore),
			LongestRun:      recordToWire(s.LongestRun),
			HighestBid:      recordToWire(s.HighestBid),
			BiggestWin:      recordToWire(s.BiggestWin),
			BiggestComeback: recordToWire(s.BiggestComeback),
		},
	}
	for bid, made := range s.ByBid {
		res.ByBid = append(res.ByBid, &nommiev1.BidStats{Bid: int32(bid), Made: comparedToWire(made)})
	}
	for _, size := range s.ByHandSize {
		res.ByHandSize = append(res.ByHandSize, &nommiev1.HandSizeStats{Cards: int32(size.Cards), Made: comparedToWire(size.Made)})
	}
	for _, trump := range s.Trumps {
		res.Trumps = append(res.Trumps, &nommiev1.TrumpStats{
			Trump:  trumpToWire(trump.Trump),
			Chosen: comparedToWire(trump.Chosen),
			Made:   comparedToWire(trump.Made),
		})
	}
	for _, ai := range s.AIs {
		res.AiPlayers = append(res.AiPlayers, &nommiev1.AiPlayerStats{
			Personality: ai.Personality,
			Name:        ai.Name,
			Version:     &nommiev1.AiVersion{Major: int32(ai.Version.Major), Minor: int32(ai.Version.Minor)},
			Picked:      tallyToWire(ai.Picked),
			Score:       meanToWire(ai.Score),
			Won:         tallyToWire(ai.Won),
			BidsMade:    tallyToWire(ai.Made),
			Beaten:      comparedToWire(ai.Beaten),
		})
	}
	return res
}

func tallyToWire(t stats.Tally) *nommiev1.Tally {
	return &nommiev1.Tally{Count: int32(t.Count), Of: int32(t.Of)}
}

func comparedToWire(c stats.Compared) *nommiev1.ComparedTally {
	return &nommiev1.ComparedTally{Others: tallyToWire(c.Others), Caller: tallyToWire(c.Viewer)}
}

func meanToWire(m stats.Mean) *nommiev1.Mean {
	return &nommiev1.Mean{Total: int64(m.Total), Count: int32(m.Count)}
}

// recordToWire returns nil for a record nobody holds.
func recordToWire(r *stats.Record) *nommiev1.StatsRecord {
	if r == nil {
		return nil
	}
	return &nommiev1.StatsRecord{
		UserId:      int64(r.Holder),
		DisplayName: r.Name,
		Value:       int32(r.Value),
		EndedAt:     timestamppb.New(r.Ended),
	}
}
