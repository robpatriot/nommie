package main

import (
	"bytes"
	"context"
	"io"
	"testing"

	"github.com/robpatriot/nommie/internal/simulator"
)

var bidsRunArgs = []string{"-games", "4", "-seed", "1", "a=reckoner:SampleDeals=0", "random", "random", "random"}

func TestBidsPrintsTheTableAsAsked(t *testing.T) {
	t.Parallel()
	path := writeRecord(t, testBuild, "run.jsonl", bidsRunArgs...)
	r := runArgs(t, testBuild, "bids", "-by", "position,trump", "-player", "random", "-each-bid", path)
	if r.err != nil {
		t.Fatal(r.err)
	}
	_, bids, _, err := simulator.Run(context.Background(), headerOf(t, path), io.Discard, 1)
	if err != nil {
		t.Fatal(err)
	}
	var want bytes.Buffer
	want.WriteString("4 games; seed 1\n")
	if err := bids.Print(&want, simulator.BidPrint{Cuts: []simulator.BidCut{simulator.ByPosition, simulator.ByTrump}, Player: "random", EachBid: true}); err != nil {
		t.Fatal(err)
	}
	if r.stdout.String() != want.String() {
		t.Errorf("standard output:\n%s\nwant:\n%s", r.stdout.String(), want.String())
	}
}

func TestBidsRefusesARecordOfAnotherCommit(t *testing.T) {
	t.Parallel()
	path := writeRecord(t, testBuild, "run.jsonl", bidsRunArgs...)
	other := testBuild
	other.Commit = "fedcba9876543210"
	r := runArgs(t, other, "bids", path)
	if r.err == nil || r.stdout.Len() != 0 {
		t.Errorf("error %v, standard output:\n%s", r.err, r.stdout.String())
	}
}
