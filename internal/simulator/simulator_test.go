package simulator_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/ai/reckoner"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/simulator"
)

var testBuild = simulator.Build{Commit: "0123456789abcdef", Modified: false, Go: "go-test", Arch: "arch-test"}

func parse(t testing.TB, spec string) simulator.Player {
	t.Helper()
	p, err := simulator.ParsePlayer(spec)
	if err != nil {
		t.Fatalf("ParsePlayer(%q): %v", spec, err)
	}
	return p
}

func newHeader(t testing.TB, seed uint64, games int, specs ...string) simulator.Header {
	t.Helper()
	var players [engine.Seats]simulator.Player
	for i, spec := range specs {
		players[i] = parse(t, spec)
	}
	h, err := simulator.NewHeader(testBuild, players, seed, games)
	if err != nil {
		t.Fatalf("NewHeader: %v", err)
	}
	return h
}

// cheap is a run of four random players: one seating, so one game is one cycle.
func cheap(t testing.TB, seed uint64, games int) simulator.Header {
	t.Helper()
	return newHeader(t, seed, games, "random", "random", "random", "random")
}

func record(t testing.TB, h simulator.Header, workers int) ([]byte, simulator.Report) {
	t.Helper()
	var buf bytes.Buffer
	report, _, _, err := simulator.Run(context.Background(), h, &buf, workers)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return buf.Bytes(), report
}

func play(t testing.TB, h simulator.Header, n int) simulator.Game {
	t.Helper()
	g, err := simulator.Play(h, n)
	if err != nil {
		t.Fatalf("Play(%d): %v", n, err)
	}
	return g
}

func TestPlayIsDeterministic(t *testing.T) {
	t.Parallel()
	h := newHeader(t, 7, 4, "reckoner:SampleDeals=0", "random", "random", "random")
	for _, n := range []int{0, 3} {
		a, b := play(t, h, n), play(t, h, n)
		if !reflect.DeepEqual(a, b) {
			t.Errorf("game %d differs between two plays: %+v and %+v", n, a, b)
		}
	}
}

func TestRunIsDeterministic(t *testing.T) {
	t.Parallel()
	h := cheap(t, 11, 4)
	a, _ := record(t, h, 1)
	b, _ := record(t, h, 1)
	if !bytes.Equal(a, b) {
		t.Errorf("two runs of one header wrote different records:\n%s\n%s", a, b)
	}
}

func TestRunSeedChangesGames(t *testing.T) {
	t.Parallel()
	one, two := cheap(t, 1, 4), cheap(t, 2, 4)
	differs := false
	for n := range one.Games {
		if !reflect.DeepEqual(play(t, one, n).Scores, play(t, two, n).Scores) {
			differs = true
		}
	}
	if !differs {
		t.Error("two run seeds gave the same scores in every game")
	}
}

func TestGamesOfARunDiffer(t *testing.T) {
	t.Parallel()
	h := cheap(t, 5, 4)
	// All four seats are one player, so every game is seated alike and only
	// the game's number can make one differ from another.
	seen := map[[engine.Seats]int]bool{}
	for n := range h.Games {
		seen[play(t, h, n).Scores] = true
	}
	if len(seen) < 2 {
		t.Errorf("%d games gave %d different score lines", h.Games, len(seen))
	}
}

func TestRecord(t *testing.T) {
	t.Parallel()
	h := cheap(t, 9, 4)
	data, report := record(t, h, 1)

	if !bytes.HasSuffix(data, []byte("\n")) {
		t.Error("the record does not end with a newline")
	}
	var lines [][]byte
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		lines = append(lines, bytes.Clone(scanner.Bytes()))
	}
	if len(lines) != h.Games+1 {
		t.Fatalf("record has %d lines, want %d", len(lines), h.Games+1)
	}

	var header simulator.Header
	if err := json.Unmarshal(lines[0], &header); err != nil {
		t.Fatalf("decoding header: %v", err)
	}
	if !reflect.DeepEqual(header, h) {
		t.Errorf("first line is %+v, want the header passed %+v", header, h)
	}

	for n, line := range lines[1:] {
		var raw map[string]json.RawMessage
		if err := json.Unmarshal(line, &raw); err != nil {
			t.Fatalf("game line %d: %v", n, err)
		}
		if _, present := raw["faults"]; present {
			t.Errorf("game %d has faults, but none were made: %s", n, line)
		}
		var winners []json.RawMessage
		if err := json.Unmarshal(raw["winners"], &winners); err != nil {
			t.Fatalf("game %d winners: %v", n, err)
		}
		for _, w := range winners {
			if len(w) == 0 || w[0] < '0' || w[0] > '9' {
				t.Errorf("game %d: winner %s is not a number", n, w)
			}
		}

		var game simulator.Game
		if err := json.Unmarshal(line, &game); err != nil {
			t.Fatalf("game line %d: %v", n, err)
		}
		if game.Number != n {
			t.Errorf("line %d holds game %d", n, game.Number)
		}
		if want := play(t, h, n); !reflect.DeepEqual(game, want) {
			t.Errorf("game %d is %+v in the record, Play gives %+v", n, game, want)
		}

		top := slices.Max(game.Scores[:])
		var want []int
		for seat, score := range game.Scores {
			if score == top {
				want = append(want, seat)
			}
		}
		got := slices.Sorted(slices.Values(game.Winners))
		if !slices.Equal(got, want) {
			t.Errorf("game %d: scores %v, winners %v; the top-scoring seats are %v", n, game.Scores, game.Winners, want)
		}
	}

	if report.Games != h.Games {
		t.Errorf("report counts %d games, want %d", report.Games, h.Games)
	}
	if len(report.Standings) != 1 {
		t.Fatalf("report has %d standings, want 1 for four copies of a player", len(report.Standings))
	}
	if len(report.Pairs) != 0 {
		t.Errorf("report has %d pairs, want none for one different player", len(report.Pairs))
	}
	if s := report.Standings[0]; s.Seats != engine.Seats*h.Games || s.Wins < float64(h.Games)-1e-9 || s.Wins > float64(h.Games)+1e-9 || s.Faults != 0 {
		t.Errorf("standing %+v: want %d seats, %d wins and no faults", s, engine.Seats*h.Games, h.Games)
	}
}

func TestNewHeader(t *testing.T) {
	t.Parallel()
	a, b, c, d := "random", "reckoner:SampleDeals=0", "reckoner:SampleDeals=0,SideLength=0.6", "reckoner:SampleDeals=0,RuffVoid=0.5"
	tests := []struct {
		name    string
		specs   []string
		games   int
		cycle   int
		want    int
		wantErr bool
	}{
		{"four different", []string{a, b, c, d}, 1, 24, 24, false},
		{"four different, just over", []string{a, b, c, d}, 25, 24, 48, false},
		{"four different, a multiple", []string{a, b, c, d}, 48, 24, 48, false},
		{"one and three copies", []string{a, b, b, b}, 1, 4, 4, false},
		{"one and three copies, 5", []string{b, b, a, b}, 5, 4, 8, false},
		{"two and two", []string{a, b, a, b}, 7, 6, 12, false},
		{"two and two, a multiple", []string{a, a, b, b}, 6, 6, 6, false},
		{"two copies and two different", []string{a, a, b, c}, 13, 12, 24, false},
		{"two copies and two different, 12", []string{a, b, c, a}, 12, 12, 12, false},
		{"four copies", []string{b, b, b, b}, 9, 1, 9, false},
		{"named differently, equal settings", []string{"reckoner:SampleDeals=0", "reckoner:SampleDeals=0,SideLength=0.3", "reckoner:SampleDeals=0", "random"}, 1, 4, 4, false},
		{"zero games", []string{a, b, c, d}, 0, 0, 0, true},
		{"negative games", []string{a, a, a, a}, -3, 0, 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var players [engine.Seats]simulator.Player
			for i, spec := range tt.specs {
				players[i] = parse(t, spec)
			}
			h, err := simulator.NewHeader(testBuild, players, 1, tt.games)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("NewHeader with %d games gave no error", tt.games)
				}
				return
			}
			if err != nil {
				t.Fatalf("NewHeader: %v", err)
			}
			if h.Games != tt.want {
				t.Errorf("games = %d, want %d", h.Games, tt.want)
			}
			if h.Cycle() != tt.cycle {
				t.Errorf("cycle = %d, want %d", h.Cycle(), tt.cycle)
			}
			if h.Format != simulator.Format || h.Build != testBuild || h.Seed != 1 || h.Players != players {
				t.Errorf("header does not carry what was passed: %+v", h)
			}
		})
	}
}

func TestNewHeaderRoundsUpToACycle(t *testing.T) {
	t.Parallel()
	specs := []string{"random", "reckoner:SampleDeals=0", "reckoner:SampleDeals=0,SideLength=0.6", "reckoner:SampleDeals=0,RuffVoid=0.5", "reckoner:SampleDeals=0,SideLength=0.3"}
	rapid.Check(t, func(t *rapid.T) {
		var players [engine.Seats]simulator.Player
		for i := range players {
			p, err := simulator.ParsePlayer(rapid.SampledFrom(specs).Draw(t, "player"))
			if err != nil {
				t.Fatal(err)
			}
			players[i] = p
		}
		games := rapid.IntRange(1, 500).Draw(t, "games")
		h, err := simulator.NewHeader(testBuild, players, 1, games)
		if err != nil {
			t.Fatal(err)
		}
		cycle := h.Cycle()
		if h.Games < games || h.Games >= games+cycle || h.Games%cycle != 0 {
			t.Fatalf("%d games with cycle %d became %d", games, cycle, h.Games)
		}
	})
}

func TestParsePlayer(t *testing.T) {
	t.Parallel()
	def := reckoner.DefaultSettings()

	t.Run("random", func(t *testing.T) {
		t.Parallel()
		p := parse(t, "random")
		if p.Name != "random" || p.Kind != ai.Random || p.Settings != nil {
			t.Errorf("got %+v", p)
		}
	})
	t.Run("reckoner has the defaults", func(t *testing.T) {
		t.Parallel()
		p := parse(t, "reckoner")
		if p.Name != "reckoner" || p.Kind != simulator.KindReckoner || p.Settings == nil || *p.Settings != def {
			t.Errorf("got %+v", p)
		}
	})
	t.Run("overrides change only the named fields", func(t *testing.T) {
		t.Parallel()
		p := parse(t, "reckoner:SideLength=0.6,RuffVoid=0.5")
		want := def
		want.SideLength = 0.6
		want.RuffVoid = 0.5
		if p.Name != "reckoner:SideLength=0.6,RuffVoid=0.5" || p.Settings == nil || *p.Settings != want {
			t.Errorf("got %+v, want settings %+v", p, want)
		}
	})

	errs := []string{
		"", "other", "Reckoner", "random:", "random:SideLength=0.6", "random:x=1",
		"reckoner:Nonexistent=1",
		"reckoner:SideLength=\"0.6\"", "reckoner:RuffVoid=true", "reckoner:RuffVoid=\"0.5\"",
		"reckoner:SideLength", "reckoner:=1", "reckoner:SideLength=",
		"reckoner:SideLength=0.6,SideLength=0.3", "reckoner:SideLength=0.6,SideLength=0.6",
		"reckoner:SideLength=0.6,",
	}
	for _, spec := range errs {
		t.Run("error "+spec, func(t *testing.T) {
			t.Parallel()
			if p, err := simulator.ParsePlayer(spec); err == nil {
				t.Errorf("ParsePlayer(%q) = %+v, want an error", spec, p)
			}
		})
	}
}

func TestParsePlayerOverrideProperty(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		ruff := rapid.Float64Range(-1000, 1000).Draw(t, "ruff")
		value := rapid.Float64Range(-1000, 1000).Draw(t, "value")
		spec := "reckoner:RuffVoid=" + strconv.FormatFloat(ruff, 'g', -1, 64) + ",SideLength=" + strconv.FormatFloat(value, 'g', -1, 64)
		p, err := simulator.ParsePlayer(spec)
		if err != nil {
			t.Fatalf("ParsePlayer(%q): %v", spec, err)
		}
		want := reckoner.DefaultSettings()
		want.RuffVoid = ruff
		want.SideLength = value
		if p.Name != spec || p.Kind != simulator.KindReckoner || p.Settings == nil || *p.Settings != want {
			t.Fatalf("ParsePlayer(%q) = %+v, want settings %+v", spec, p, want)
		}
	})
}

// TestPinnedRecord pins the SHA-256 of the record of one small run, so that a
// change in results on another machine or Go version fails here. It pins
// output, not quality of play. A deliberate change to a player or to
// reckoner.DefaultSettings changes the hash, and so does a new field of
// reckoner.Settings, since the header records every field; the pin is then
// updated to the new value. Any other change to it is a fault.
//
// Identical results are promised only on one processor type, and the pin was
// taken on amd64, so the test does not run elsewhere.
func TestPinnedRecord(t *testing.T) {
	t.Parallel()
	if runtime.GOARCH != "amd64" {
		t.Skipf("the record is pinned for amd64; this is %s", runtime.GOARCH)
	}
	h := newHeader(t, 1, 4, "reckoner:SampleDeals=0", "random", "random", "random")
	data, _ := record(t, h, 4)
	sum := sha256.Sum256(data)
	const pinned = "186ced7b17fb0627c76585567e1a6cfe0649191cc6edf913ea9e4d22c0369e10"
	if got := hex.EncodeToString(sum[:]); got != pinned {
		t.Errorf("record hash is %s, pinned %s", got, pinned)
	}
}
