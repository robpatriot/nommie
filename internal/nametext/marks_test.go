package nametext_test

import (
	"errors"
	"strings"
	"testing"
	"unicode"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/nametext"
)

const acute = "\u0301"

// capped drops, from a name without hidden characters, every mark of category
// Mn or Me that follows three others on the same character. The emoji
// selectors neither count nor end a run.
func capped(s string) string {
	var out strings.Builder
	run := 0
	for _, r := range s {
		switch {
		case r == 0xFE0E || r == 0xFE0F:
		case unicode.In(r, unicode.Mn, unicode.Me):
			run++
			if run > 3 {
				continue
			}
		default:
			run = 0
		}
		out.WriteRune(r)
	}
	return out.String()
}

func requireStacked(t *testing.T, in, cleaned string) {
	t.Helper()
	if err := nametext.Check(in); !errors.Is(err, nametext.ErrStacked) {
		t.Errorf("Check(%+q) = %v, want ErrStacked", in, err)
	}
	if got := nametext.Clean(in); got != cleaned {
		t.Errorf("Clean(%+q) = %+q, want %+q", in, got, cleaned)
	}
}

func TestThreeMarksOnOneCharacterAreTheMost(t *testing.T) {
	t.Parallel()
	if nametext.MaxMarks != 3 {
		t.Errorf("MaxMarks = %d, want 3", nametext.MaxMarks)
	}
	// Four different marks, so that the ones kept are the first.
	const three = "\u0301\u0302\u0303"
	requireAccepted(t, "a"+three)
	requireAccepted(t, "a"+three+"b"+three+" "+three)
	requireStacked(t, "a"+three+"\u0304", "a"+three)
	requireStacked(t, "Sa"+three+"\u0304\u0308m", "Sa"+three+"m")
	requireStacked(t, "ab"+three+"\u0304c"+three+"\u0304", "ab"+three+"c"+three)
	// Enclosing marks count with the others.
	requireStacked(t, "a\u20dd\u20dd\u20dd\u20dd", "a\u20dd\u20dd\u20dd")
	requireStacked(t, "a"+three+"\u20dd", "a"+three)
}

func TestLeadingMarksCountAsARun(t *testing.T) {
	t.Parallel()
	three := strings.Repeat(acute, 3)
	requireAccepted(t, three)
	requireStacked(t, three+acute, three)
	requireStacked(t, three+acute+"Sam", three+"Sam")
}

func TestSpacingMarksAndOtherCharactersEndARun(t *testing.T) {
	t.Parallel()
	three := strings.Repeat(acute, 3)
	for _, between := range []string{
		"\u093e", "\u0bbe", "\u0903", // spacing marks
		"b", " ", "1", "\u2602",
	} {
		requireAccepted(t, "a"+three+between+three)
		requireStacked(t, "a"+three+between+three+acute, "a"+three+between+three)
	}
	// Spacing marks do not count.
	requireAccepted(t, "\u0915"+strings.Repeat("\u093e", 8))
}

func TestTheEmojiSelectorsNeitherCountNorEndARun(t *testing.T) {
	t.Parallel()
	three := strings.Repeat(acute, 3)
	for _, sel := range []string{"\ufe0e", "\ufe0f"} {
		requireAccepted(t, "\u2602"+sel+three)
		requireStacked(t, "\u2602"+sel+three+acute, "\u2602"+sel+three)
	}
	for _, key := range []string{"0", "1", "9", "#", "*"} {
		requireAccepted(t, key+"\ufe0f\u20e3")
		requireAccepted(t, "Sam "+key+"\ufe0f\u20e3"+key+"\ufe0f\u20e3")
	}
	// The key is one mark of the three.
	requireAccepted(t, "1\ufe0f\u20e3"+acute+acute)
	requireStacked(t, "1\ufe0f\u20e3"+three, "1\ufe0f\u20e3"+acute+acute)
}

func TestNamesInOrdinarySpellingAreNotStacked(t *testing.T) {
	t.Parallel()
	for _, name := range []string{
		"Nguye\u0302\u0303n Thi\u0323 Ho\u0302\u0300ng", // Vietnamese, decomposed
		"Pha\u0323m \u0110u\u031b\u0301c",
		"\u0e1c\u0e39\u0e49\u0e43\u0e2b\u0e0d\u0e48", "\u0e19\u0e49\u0e33\u0e1c\u0e36\u0e49\u0e07", // Thai
		"\u05e9\u05c1\u05bc\u05b8\u05dc\u05d5\u05b9\u05dd",                          // Hebrew: three points on shin
		"\u0645\u064f\u062d\u064e\u0645\u0651\u064e\u062f",                          // Arabic
		"\u0939\u093f\u0928\u094d\u0926\u0940 \u092a\u094d\u0930\u093f\u092f\u093e", // Hindi
		"\u0915\u0943\u0937\u094d\u0923",
		"\u0ba4\u0bae\u0bbf\u0bb4\u0bcd\u0b9a\u0bcd\u0b9a\u0bc6\u0bb2\u0bcd\u0bb5\u0bbf", // Tamil
		"\u0b95\u0bbe\u0bb0\u0bcd\u0ba4\u0bcd\u0ba4\u0bbf\u0b95\u0bcd",
	} {
		requireAccepted(t, name)
	}
}

func TestAHiddenCharacterIsReportedBeforeStacking(t *testing.T) {
	t.Parallel()
	four := strings.Repeat(acute, 4)
	three := strings.Repeat(acute, 3)
	for _, c := range []struct{ in, cleaned string }{
		{"a\u200b" + four, "a" + three},
		{"a" + four + "\u200b", "a" + three},
		{"a" + four + " b\x07", "a" + three + " b"},
		// A hidden character between marks does not split a run.
		{"a" + acute + acute + "\u200b" + acute + acute, "a" + three},
		{"a" + three + "\u202e" + three, "a" + three},
		// Nor does a hidden mark, which does not count either.
		{"a" + acute + acute + "\u034f" + acute + acute, "a" + three},
		{"a" + acute + acute + "\ufe00" + acute, "a" + three},
		// A selector out of place is hidden.
		{"a" + acute + acute + "\ufe0f" + acute + acute, "a" + three},
	} {
		requireRefused(t, c.in, c.cleaned)
	}
}

// marksOf are the runes of a table that no rule hides.
func marksOf(tables ...*unicode.RangeTable) []rune {
	hidden := map[rune]bool{0xFE0E: true, 0xFE0F: true}
	for _, r := range alwaysHiddenRunes() {
		hidden[r] = true
	}
	var out []rune
	for _, table := range tables {
		for _, r16 := range table.R16 {
			for r := rune(r16.Lo); r <= rune(r16.Hi); r += rune(r16.Stride) {
				if !hidden[r] {
					out = append(out, r)
				}
			}
		}
		for _, r32 := range table.R32 {
			for r := rune(r32.Lo); r <= rune(r32.Hi); r += rune(r32.Stride) {
				if !hidden[r] {
					out = append(out, r)
				}
			}
		}
	}
	return out
}

// For any mix of characters, marks and hidden characters, Clean removes the
// hidden ones and then the marks past the third of each run, and Check reports
// which fault there was.
func TestCleanKeepsTheFirstThreeMarksOfEachRun(t *testing.T) {
	t.Parallel()
	type piece struct{ in, out string }
	whole := func(s string) piece { return piece{s, s} }
	text := func(r rune) piece { return whole(string(r)) }

	mark := rapid.Map(rapid.SampledFrom(marksOf(unicode.Mn, unicode.Me)), text)
	other := rapid.OneOf(
		rapid.Map(rapid.SampledFrom(marksOf(unicode.Mc)), text),
		rapid.Map(rapid.SampledFrom([]string{
			"a", "\u00e9", " ", "1", "\u2602", heart, "\u2602\ufe0e", keycapOne, family,
		}), whole),
	)
	hidden := rapid.Map(rapid.SampledFrom(alwaysHiddenRunes()), func(r rune) piece {
		return piece{string(r), ""}
	})
	// A character that only an emoji may hold, between two letters.
	misplaced := rapid.Map(rapid.SampledFrom([]string{"\u200d", "\ufe0f", "\ufe0e"}), func(s string) piece {
		return piece{"x" + s + "y", "xy"}
	})
	// Marks are drawn often enough to stack.
	gen := rapid.OneOf(mark, mark, mark, other, hidden, misplaced)
	clean := rapid.OneOf(mark, mark, mark, other)

	rapid.Check(t, func(t *rapid.T) {
		from := gen
		if rapid.Bool().Draw(t, "nothing hidden") {
			from = clean
		}
		var in, out strings.Builder
		for _, p := range rapid.SliceOfN(from, 0, 16).Draw(t, "pieces") {
			in.WriteString(p.in)
			out.WriteString(p.out)
		}
		s, shown := in.String(), out.String()
		want := capped(shown)
		c := nametext.Clean(s)
		if c != want {
			t.Fatalf("Clean(%+q) = %+q, want %+q", s, c, want)
		}
		var wantErr error
		switch {
		case shown != s:
			wantErr = nametext.ErrHidden
		case want != s:
			wantErr = nametext.ErrStacked
		}
		if err := nametext.Check(s); !errors.Is(err, wantErr) {
			t.Fatalf("Check(%+q) = %v, want %v", s, err, wantErr)
		}
		if err := nametext.Check(c); err != nil {
			t.Fatalf("Check(%+q) = %v", c, err)
		}
	})
}
