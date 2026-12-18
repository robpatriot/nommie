package simulator_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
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

// recordText writes a record by hand: one value to a line.
func recordText(t tb, values ...any) string {
	t.Helper()
	var sb strings.Builder
	for _, v := range values {
		sb.WriteString(recordJSON(t, v))
		sb.WriteString("\n")
	}
	return sb.String()
}

func plainGame(n int) simulator.Game {
	return simulator.Game{Number: n, Scores: [engine.Seats]int{n, 1, 2, 3}, Winners: []int{0}}
}

func plainGames(from, to int) []any {
	var out []any
	for n := from; n < to; n++ {
		out = append(out, plainGame(n))
	}
	return out
}

// readAll reads every game, returning them and the error that ended the read.
func readAll(rr *simulator.RecordReader) ([]simulator.Game, error) {
	var games []simulator.Game
	for {
		g, err := rr.Next()
		if err != nil {
			return games, err
		}
		games = append(games, g)
	}
}

func recordHeader8(t tb) simulator.Header {
	t.Helper()
	h := makeHeader(t, 1, 8, "a=reckoner:SampleDeals=0", "random", "random", "random")
	if h.Games != 8 {
		t.Fatalf("games = %d, want 8", h.Games)
	}
	return h
}

// Criterion 1.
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

// Criterion 2.
func TestReportFromRecordPrintsLikeRunsReport(t *testing.T) {
	t.Parallel()
	h := recordHeader8(t)
	report, _, record := runAll(t, h, 2)
	rr, err := simulator.OpenRecord(bytes.NewReader(record))
	if err != nil {
		t.Fatal(err)
	}
	read := mustReport(t, rr.Header())
	games, err := readAll(rr)
	if err != io.EOF {
		t.Fatal(err)
	}
	addGames(t, &read, games...)
	if got, want := printed(t, read), printed(t, report); got != want {
		t.Errorf("printed report differs:\n%s\nwant\n%s", got, want)
	}
}

// Criterion 3.
func TestOpenRecordRefuses(t *testing.T) {
	t.Parallel()
	h := recordHeader8(t)
	with := func(change func(h *simulator.Header)) string {
		b := h
		change(&b)
		return recordText(t, b) + recordText(t, plainGames(0, 1)...)
	}
	withField := func() string {
		var m map[string]any
		if err := json.Unmarshal([]byte(recordJSON(t, h)), &m); err != nil {
			t.Fatal(err)
		}
		m["extra"] = 1
		return recordText(t, m)
	}
	tests := map[string]string{
		"empty":               "",
		"white space only":    " \n\n",
		"array":               "[1,2]\n",
		"null":                "null\n",
		"number":              "5\n",
		"not json":            "hello\n",
		"other format":        with(func(h *simulator.Header) { h.Format = "nommie-simulator/0" }),
		"not a whole cycle":   with(func(h *simulator.Header) { h.Games = 6 }),
		"zero games":          with(func(h *simulator.Header) { h.Games = 0 }),
		"unknown kind":        with(func(h *simulator.Header) { h.Players[1].Kind = "other" }),
		"field no header has": withField(),
	}
	for name, input := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rr, err := simulator.OpenRecord(strings.NewReader(input))
			if err == nil {
				t.Error("OpenRecord returned no error")
			}
			if rr != nil {
				t.Error("OpenRecord returned a reader with its error")
			}
		})
	}
}

// Criteria 4 and 5.
func TestNextRefuses(t *testing.T) {
	t.Parallel()
	h := recordHeader8(t)
	badWinners := func(n int, w []int) simulator.Game {
		g := plainGame(n)
		g.Winners = w
		return g
	}
	cat := func(parts ...[]any) []any {
		var out []any
		for _, p := range parts {
			out = append(out, p...)
		}
		return out
	}
	tests := []struct {
		name  string
		input string
		good  int    // games that read before the error
		due   int    // the number named in the error
		text  string // text the error must hold, besides "game N"
	}{
		{"cut short", recordText(t, append([]any{h}, plainGames(0, 5)...)...), 5, 5, "cut short: 5 of 8 games"},
		{"one game short", recordText(t, append([]any{h}, plainGames(0, 7)...)...), 7, 7, "cut short: 7 of 8 games"},
		{"ends inside a game", recordText(t, append([]any{h}, plainGames(0, 5)...)...) + `{"game":5,"sco`, 5, 5, "cut short: 5 of 8 games"},
		{"no games", recordText(t, h), 0, 0, "cut short: 0 of 8 games"},
		{"gap", recordText(t, cat([]any{h}, plainGames(0, 2), plainGames(3, 4))...), 2, 2, ""},
		{"repeat", recordText(t, cat([]any{h}, plainGames(0, 2), plainGames(1, 2))...), 2, 2, ""},
		{"start at 1", recordText(t, cat([]any{h}, plainGames(1, 3))...), 0, 0, ""},
		{"more than the header counts", recordText(t, cat([]any{h}, plainGames(0, 9))...), 8, 8, "more than 8 games"},
		{"junk after the last game", recordText(t, cat([]any{h}, plainGames(0, 8))...) + "x\n", 8, 8, "more than 8 games"},
		{"array as a game", recordText(t, cat([]any{h}, plainGames(0, 3), []any{[]int{1}})...), 3, 3, ""},
		{"null as a game", recordText(t, cat([]any{h}, plainGames(0, 3))...) + "null\n", 3, 3, ""},
		{"number as a game", recordText(t, cat([]any{h}, plainGames(0, 3))...) + "7\n", 3, 3, ""},
		{"unknown field in a game", recordText(t, h) + `{"game":0,"scores":[1,2,3,4],"winners":[0],"extra":1}` + "\n", 0, 0, ""},
		{"no winners", recordText(t, cat([]any{h}, plainGames(0, 2), []any{badWinners(2, nil)})...), 2, 2, ""},
		{"empty winners", recordText(t, cat([]any{h}, plainGames(0, 2), []any{badWinners(2, []int{})})...), 2, 2, ""},
		{"five winners", recordText(t, cat([]any{h}, plainGames(0, 1), []any{badWinners(1, []int{0, 1, 2, 3, 0})})...), 1, 1, ""},
		{"seat 4", recordText(t, cat([]any{h}, []any{badWinners(0, []int{4})})...), 0, 0, ""},
		{"seat -1", recordText(t, cat([]any{h}, []any{badWinners(0, []int{-1})})...), 0, 0, ""},
		{"a seat twice", recordText(t, cat([]any{h}, plainGames(0, 4), []any{badWinners(4, []int{2, 2})})...), 4, 4, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rr, err := simulator.OpenRecord(strings.NewReader(tt.input))
			if err != nil {
				t.Fatal(err)
			}
			games, err := readAll(rr)
			if err == nil || err == io.EOF {
				t.Fatalf("read ended with %v, want an error", err)
			}
			if len(games) != tt.good {
				t.Errorf("%d games read before the error, want %d", len(games), tt.good)
			}
			if want := fmt.Sprintf("game %d", tt.due); !strings.Contains(err.Error(), want) {
				t.Errorf("error %q does not contain %q", err, want)
			}
			if tt.text != "" && !strings.Contains(err.Error(), tt.text) {
				t.Errorf("error %q does not contain %q", err, tt.text)
			}
			for range 3 {
				if _, again := rr.Next(); again == nil {
					t.Error("Next returned no error after an error")
				}
			}
		})
	}
}

func TestNextAcceptsWhiteSpaceAfterTheLastGame(t *testing.T) {
	t.Parallel()
	h := recordHeader8(t)
	input := recordText(t, append([]any{h}, plainGames(0, 8)...)...) + " \n\n\t "
	rr, err := simulator.OpenRecord(strings.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	games, err := readAll(rr)
	if err != io.EOF || len(games) != 8 {
		t.Errorf("%d games and error %v, want 8 and io.EOF", len(games), err)
	}
}

// Criterion 5a.
func TestRecordReadsWithoutLineBreaks(t *testing.T) {
	t.Parallel()
	h := recordHeader8(t)
	_, _, record := runAll(t, h, 2)
	read := func(b []byte) []simulator.Game {
		rr, err := simulator.OpenRecord(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(rr.Header(), h) {
			t.Errorf("header %+v, want %+v", rr.Header(), h)
		}
		games, err := readAll(rr)
		if err != io.EOF {
			t.Fatal(err)
		}
		return games
	}
	lines := read(record)
	spaced := read(bytes.ReplaceAll(record, []byte("\n"), []byte(" ")))
	if len(lines) != 8 || !reflect.DeepEqual(lines, spaced) {
		t.Errorf("games read with spaces differ:\n%+v\n%+v", spaced, lines)
	}
}

func TestCutShortRecordIsNotEOF(t *testing.T) {
	t.Parallel()
	h := recordHeader8(t)
	rr, err := simulator.OpenRecord(strings.NewReader(recordText(t, append([]any{h}, plainGames(0, 5)...)...)))
	if err != nil {
		t.Fatal(err)
	}
	_, err = readAll(rr)
	if errors.Is(err, io.EOF) {
		t.Errorf("a cut-short record ended with %v, which is io.EOF", err)
	}
}
