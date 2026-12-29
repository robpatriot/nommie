package simulator_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/simulator"
)

func recordJSON(t tb, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	return string(b)
}

func plainGame(n int) simulator.Game {
	return simulator.Game{Number: n, Scores: [engine.Seats]int{n, 1, 2, 3}, Winners: []int{0}}
}

func recordHeader8(t tb) simulator.Header {
	t.Helper()
	h := makeHeader(t, 1, 8, "a=reckoner:SampleDeals=0", "random", "random", "random")
	if h.Games != 8 {
		t.Fatalf("games = %d, want 8", h.Games)
	}
	return h
}

func TestRecordReadBackGivesHeaderAndGames(t *testing.T) {
	t.Parallel()
	h := recordHeader8(t)
	_, _, record := runAll(t, h, 2)
	rr, err := simulator.OpenRecord(bytes.NewReader(record))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rr.Header(), h) {
		t.Errorf("header %+v, want %+v", rr.Header(), h)
	}
	for n := range h.Games {
		want, err := simulator.Play(h, n)
		if err != nil {
			t.Fatal(err)
		}
		got, err := rr.Next()
		if err != nil {
			t.Fatalf("game %d: %v", n, err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("game %d: %+v, want %+v", n, got, want)
		}
	}
	for range 3 {
		if _, err := rr.Next(); err != io.EOF {
			t.Errorf("after the last game Next returned %v, want io.EOF", err)
		}
	}
}

func TestCutShortRecordIsRefused(t *testing.T) {
	t.Parallel()
	h := recordHeader8(t)
	input := recordJSON(t, h) + "\n"
	for n := range 5 {
		input += recordJSON(t, plainGame(n)) + "\n"
	}
	rr, err := simulator.OpenRecord(strings.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	games := 0
	for ; err == nil; games++ {
		_, err = rr.Next()
	}
	if errors.Is(err, io.EOF) || games-1 != 5 {
		t.Errorf("%d games read, then %v; want 5 and an error that is not io.EOF", games-1, err)
	}
}
