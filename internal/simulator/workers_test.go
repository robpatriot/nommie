package simulator_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	"github.com/robpatriot/nommie/internal/simulator"
)

func TestWorkersDoNotChangeTheResult(t *testing.T) {
	t.Parallel()
	lineups := []struct {
		name  string
		games int
		specs []string
	}{
		{"four different players", 24, []string{"random", "reckoner:SampleDeals=0", "reckoner:SampleDeals=0,SideLength=0.6", "reckoner:SampleDeals=0,RuffVoid=0.5"}},
		{"one reckoner and three random", 8, []string{"reckoner:SampleDeals=0", "random", "random", "random"}},
	}
	for _, l := range lineups {
		t.Run(l.name, func(t *testing.T) {
			t.Parallel()
			h := newHeader(t, 17, l.games, l.specs...)
			if h.Games != l.games {
				t.Fatalf("header has %d games, want %d", h.Games, l.games)
			}
			wantRecord, wantReport := record(t, h, 1)
			for _, workers := range []int{2, 3, 8, h.Games + 7} {
				t.Run(fmt.Sprintf("%d workers", workers), func(t *testing.T) {
					t.Parallel()
					gotRecord, gotReport := record(t, h, workers)
					if !bytes.Equal(gotRecord, wantRecord) {
						t.Errorf("record with %d workers differs from the record with 1", workers)
					}
					if !reflect.DeepEqual(gotReport, wantReport) {
						t.Errorf("report with %d workers is %+v, with 1 worker %+v", workers, gotReport, wantReport)
					}
				})
			}
		})
	}
}

func TestRunRefusesFewerThanOneWorker(t *testing.T) {
	t.Parallel()
	h := cheap(t, 1, 4)
	for _, workers := range []int{0, -1, -100} {
		t.Run(fmt.Sprint(workers), func(t *testing.T) {
			t.Parallel()
			var buf bytes.Buffer
			if _, _, _, err := simulator.Run(context.Background(), h, &buf, workers); err == nil {
				t.Error("Run returned no error")
			}
			if buf.Len() != 0 {
				t.Errorf("Run wrote %q, want nothing", buf.Bytes())
			}
		})
	}
}

func TestParallelRecordLinesAreThePlayedGames(t *testing.T) {
	t.Parallel()
	h := cheap(t, 23, 40)
	data, _ := record(t, h, 8)
	lines := bytes.Split(data, []byte("\n"))
	if len(lines) != h.Games+2 || len(lines[len(lines)-1]) != 0 {
		t.Fatalf("record has %d newline-separated parts, want the header, %d games and a final newline", len(lines), h.Games)
	}
	for n := range h.Games {
		want, err := json.Marshal(play(t, h, n))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(lines[n+1], want) {
			t.Errorf("line for game %d is %s, want %s", n, lines[n+1], want)
		}
	}
}
