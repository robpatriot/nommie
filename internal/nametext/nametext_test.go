package nametext_test

import (
	"errors"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/nametext"
)

type span struct{ from, to rune }

// alwaysHidden lists the characters no name may hold wherever they stand.
var alwaysHidden = []span{
	{0x0000, 0x001F}, {0x007F, 0x009F}, // control characters
	{0x200E, 0x200F}, {0x061C, 0x061C}, // direction marks
	{0x202A, 0x202E}, {0x2066, 0x2069}, // embeddings, overrides, isolates
	{0x200B, 0x200C}, {0x2060, 0x2060}, {0x00AD, 0x00AD}, {0xFEFF, 0xFEFF},
	{0x115F, 0x1160}, {0x3164, 0x3164}, {0xFFA0, 0xFFA0}, {0x2800, 0x2800}, // blank
	{0x1D159, 0x1D159},                                   // the null notehead, also blank
	{0x180E, 0x180E}, {0x034F, 0x034F}, {0x2061, 0x2064}, // invisible
	{0x2028, 0x2029},
	{0x17B4, 0x17B5},                   // Khmer vowel signs that are never drawn
	{0x180B, 0x180D}, {0x180F, 0x180F}, // Mongolian variation selectors
	{0xFE00, 0xFE0D}, {0xE0100, 0xE01EF}, // the other variation selectors
	{0xE0001, 0xE0001}, {0xE0020, 0xE007F}, // tags
}

func alwaysHiddenRunes() []rune {
	var out []rune
	for _, s := range alwaysHidden {
		for r := s.from; r <= s.to; r++ {
			out = append(out, r)
		}
	}
	return out
}

// contextual are the characters an emoji may hold.
func contextual(r rune) bool { return r == 0xFE0E || r == 0xFE0F || r == 0x200D }

func requireRefused(t *testing.T, in, cleaned string) {
	t.Helper()
	if err := nametext.Check(in); !errors.Is(err, nametext.ErrHidden) {
		t.Errorf("Check(%+q) = %v, want ErrHidden", in, err)
	}
	if got := nametext.Clean(in); got != cleaned {
		t.Errorf("Clean(%+q) = %+q, want %+q", in, got, cleaned)
	}
}

func requireAccepted(t *testing.T, in string) {
	t.Helper()
	if err := nametext.Check(in); err != nil {
		t.Errorf("Check(%+q) = %v, want nil", in, err)
	}
	if got := nametext.Clean(in); got != in {
		t.Errorf("Clean(%+q) = %+q, want it unchanged", in, got)
	}
}

func TestEveryHiddenCharacterIsRefusedAndRemoved(t *testing.T) {
	t.Parallel()
	for _, r := range alwaysHiddenRunes() {
		h := string(r)
		requireRefused(t, h, "")
		requireRefused(t, "a"+h+"b", "ab")
		requireRefused(t, h+"ab", "ab")
		requireRefused(t, "ab"+h, "ab")
		// A symbol before it makes no difference.
		requireRefused(t, "\u2602"+h, "\u2602")
		if t.Failed() {
			t.Fatalf("first failure at U+%04X", r)
		}
	}
}

func TestOrdinaryNamesAreAccepted(t *testing.T) {
	t.Parallel()
	for _, name := range []string{
		"", "Sam", "Ann Lee", "O'Brien-Smith Jr.", "Player #1 (*)", "R&D 100%",
		"Zo\u00eb", "Zoe\u0308", "Fran\u00e7ois \u00c5ngstr\u00f6m", "S\u00f8ren \u0141\u00f3d\u017a",
		"\u0645\u062d\u0645\u062f", "\u0645\u064f\u062d\u064e\u0645\u0651\u064e\u062f", // Arabic, with vowel marks
		"\u0600\u0661", "\u06dd\u0661", "\u070f\u0710", // signs of a format category that are drawn
		"\u05d3\u05d5\u05d3", "\u05e9\u05b8\u05c1\u05dc\u05d5\u05b9\u05dd", // Hebrew, with points
		"\u092a\u094d\u0930\u093f\u092f\u093e", "\u0939\u093f\u0928\u094d\u0926\u0940", // Hindi
		"\u5c71\u7530\u592a\u90ce", "\u3055\u304f\u3089", "\u30ab\u30bf\u30ab\u30ca", "\uff76\uff9e", // Japanese
		"\ud55c\uae00", "\u0e2a\u0e27\u0e31\u0e2a\u0e14\u0e35", "\u0394\u03b7\u03bc\u03ae\u03c4\u03c1\u03b7\u03c2", "\u0418\u0432\u0430\u043d",
	} {
		requireAccepted(t, name)
	}
}

const (
	heart     = "\u2764\ufe0f"
	family    = "\U0001f468\u200d\U0001f469\u200d\U0001f467\u200d\U0001f466"
	rainbow   = "\U0001f3f3\ufe0f\u200d\U0001f308"
	astronaut = "\U0001f9d1\U0001f3fd\u200d\U0001f680"
	fireHeart = "\u2764\ufe0f\u200d\U0001f525"
	keycapOne = "1\ufe0f\u20e3"
	france    = "\U0001f1eb\U0001f1f7"
)

func TestOrdinaryEmojiAreAccepted(t *testing.T) {
	t.Parallel()
	for _, name := range []string{
		heart, family, rainbow, astronaut, fireHeart, keycapOne, france,
		"#\ufe0f\u20e3", "*\ufe0f\u20e3", "0\ufe0f\u20e3", "9\ufe0f\u20e3",
		"\u2602\ufe0e", "\u263a\ufe0f", "\u00a9\ufe0f", "\u00ae\ufe0f", "\u2122\ufe0f",
		"\u2194\ufe0f", "\u25b6\ufe0f", "\u2934\ufe0f", "\u203c\ufe0f", "\u2049\ufe0f",
		"\u2139\ufe0f", "\u3030\ufe0f", "\u24c2\ufe0f",
		"\U0001f44d\U0001f3ff", "\U0001f3f4\u200d\u2620\ufe0f", "\U0001f3c3\u200d\u2640\ufe0f",
		"\U0001f468\U0001f3fb\u200d\u2695\ufe0f",
		"\U0001f469\u200d\u2764\ufe0f\u200d\U0001f48b\u200d\U0001f468",
		"Sam " + heart + " " + family + france,
	} {
		requireAccepted(t, name)
	}
}

// U+303D is an emoji too.
func TestThePartAlternationMarkEmojiIsAccepted(t *testing.T) {
	t.Parallel()
	requireAccepted(t, "\u303d\ufe0f")
}

func TestTheSubdivisionFlagsAreRefused(t *testing.T) {
	t.Parallel()
	for _, code := range []string{"gbeng", "gbsct", "gbwls"} {
		flag := "\U0001f3f4"
		for _, c := range code {
			flag += string(0xE0000 + c)
		}
		flag += "\U000e007f"
		requireRefused(t, flag, "\U0001f3f4")
	}
}

func TestEmojiCharactersOutsideAnEmojiAreRefused(t *testing.T) {
	t.Parallel()
	const man, woman = "\U0001f468", "\U0001f469"
	for _, c := range []struct{ in, cleaned string }{
		// A style selector with no symbol before it.
		{"a\ufe0f", "a"}, {"a\ufe0e", "a"}, {"\ufe0f", ""}, {"\ufe0fa", "a"},
		{"1\ufe0f", "1"}, {"#\ufe0f", "#"}, {"a\ufe0f\u20e3", "a\u20e3"},
		{"1\ufe0fa\u20e3", "1a\u20e3"}, {" \ufe0f", " "},
		// Two in a row.
		{"\u2602\ufe0f\ufe0f", "\u2602\ufe0f"},
		{man + "\u200d\u200d" + woman, ""},
		// A joiner that does not stand between two emoji.
		{"a\u200db", "ab"}, {"\u200d", ""}, {"\u200d" + man, man}, {man + "\u200d", man},
		{"a\u200d" + man, "a" + man}, {man + "\u200da", man + "a"},
		{man + "\u200d " + woman, man + " " + woman},
		// A non-joiner between emoji is no joiner.
		{man + "\u200c" + woman, man + woman},
	} {
		if strings.Contains(c.in, "\u200d\u200d") {
			// Which of the two goes is not said.
			if err := nametext.Check(c.in); !errors.Is(err, nametext.ErrHidden) {
				t.Errorf("Check(%+q) = %v, want ErrHidden", c.in, err)
			}
			continue
		}
		requireRefused(t, c.in, c.cleaned)
	}
}

// The rule takes any symbol for an emoji, since the standard library has no
// table of emoji.
func TestASymbolIsTakenForAnEmoji(t *testing.T) {
	t.Parallel()
	requireAccepted(t, "\u2192\u200d\u2192")
	requireAccepted(t, "\u2211\ufe0f")
}

// Mathematical signs on a keyboard are no emoji, though Unicode files them
// with symbols that are.
func TestAPlainSignTakesNoEmojiCharacter(t *testing.T) {
	t.Parallel()
	requireRefused(t, "+\u200d+", "++")
	requireRefused(t, "a=\ufe0fb", "a=b")
}

// A keycap is written with U+FE0F, so the text style selector makes none.
func TestTheTextStyleSelectorMakesNoKeycap(t *testing.T) {
	t.Parallel()
	requireRefused(t, "1\ufe0e\u20e3", "1\u20e3")
}

// units are pieces that are each wholly acceptable.
func units() []string {
	return []string{
		"a", "Z", "1", "#", " ", "\u00e9", "\u0301", "\u0645", "\u05d3", "\u0939", "\u094d", "\u65e5",
		"\U0001f600", heart, family, rainbow, astronaut, fireHeart, keycapOne, france,
	}
}

// parts are the pieces of emoji, which may or may not be hidden where they
// fall.
func parts() []string {
	return []string{
		"\u200d", "\ufe0f", "\ufe0e", "\u20e3", "\U0001f3fd", "\U0001f468", "\U0001f3f4",
		"\u2602", "\u2764", "1", "*", "a", " ",
	}
}

func joined(t *rapid.T, label string, g *rapid.Generator[string]) string {
	return strings.Join(rapid.SliceOfN(g, 0, 12).Draw(t, label), "")
}

func anyName() *rapid.Generator[string] {
	hidden := rapid.Map(rapid.SampledFrom(alwaysHiddenRunes()), func(r rune) string { return string(r) })
	piece := rapid.OneOf(rapid.SampledFrom(units()), rapid.SampledFrom(parts()), hidden)
	return rapid.OneOf(
		rapid.Custom(func(t *rapid.T) string { return joined(t, "pieces", piece) }),
		rapid.String(),
	)
}

func isSubsequence(sub, of string) bool {
	rest := []rune(sub)
	for _, r := range of {
		if len(rest) > 0 && rest[0] == r {
			rest = rest[1:]
		}
	}
	return len(rest) == 0
}

func TestCleanAndCheckAgree(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		s := anyName().Draw(t, "name")
		c := nametext.Clean(s)
		if err := nametext.Check(c); err != nil {
			t.Fatalf("Check(Clean(%+q) = %+q) = %v", s, c, err)
		}
		if again := nametext.Clean(c); again != c {
			t.Fatalf("Clean is not idempotent on %+q: %+q then %+q", s, c, again)
		}
		err := nametext.Check(s)
		if (err == nil) != (c == s) {
			t.Fatalf("Check(%+q) = %v, but Clean gives %+q", s, err, c)
		}
		if err != nil && !errors.Is(err, nametext.ErrHidden) && !errors.Is(err, nametext.ErrStacked) {
			t.Fatalf("Check(%+q) = %v, want ErrHidden or ErrStacked", s, err)
		}
		if !utf8.ValidString(c) || !isSubsequence(c, s) {
			t.Fatalf("Clean(%+q) = %+q is not a subsequence", s, c)
		}
	})
}

func TestCleanKeepsNoHiddenCharacter(t *testing.T) {
	t.Parallel()
	hidden := map[rune]bool{}
	for _, r := range alwaysHiddenRunes() {
		hidden[r] = true
	}
	// Of pieces whose characters are all known, only those of the list,
	// those an emoji may hold and stacked marks can go.
	rest := func(s string) string {
		return strings.Map(func(r rune) rune {
			if hidden[r] || contextual(r) || unicode.In(r, unicode.Mn, unicode.Me) {
				return -1
			}
			return r
		}, s)
	}
	alphabet := append(units(), parts()...)
	for _, r := range alwaysHiddenRunes() {
		alphabet = append(alphabet, string(r))
	}
	rapid.Check(t, func(t *rapid.T) {
		s := joined(t, "pieces", rapid.SampledFrom(alphabet))
		c := nametext.Clean(s)
		for _, r := range c {
			if hidden[r] {
				t.Fatalf("Clean(%+q) = %+q keeps U+%04X", s, c, r)
			}
		}
		if rest(c) != rest(s) {
			t.Fatalf("Clean(%+q) = %+q removes more than hidden characters", s, c)
		}
	})
}

// Hidden characters put between whole letters and emoji are all that goes.
func TestCleanRemovesExactlyWhatWasSlippedIn(t *testing.T) {
	t.Parallel()
	type piece struct{ in, out string }
	var pieces []piece
	for _, u := range units() {
		pieces = append(pieces, piece{u, u})
	}
	for _, r := range alwaysHiddenRunes() {
		pieces = append(pieces, piece{string(r), ""})
	}
	// Emoji characters out of place, between two letters.
	for _, c := range []string{"\u200d", "\ufe0f", "\ufe0e"} {
		pieces = append(pieces, piece{"x" + c + "y", "xy"})
	}
	gen := rapid.OneOf(
		rapid.SampledFrom(pieces[:len(units())]),
		rapid.SampledFrom(pieces[len(units()):]),
		rapid.SampledFrom(pieces[len(pieces)-3:]),
	)
	rapid.Check(t, func(t *rapid.T) {
		var in, out strings.Builder
		for _, p := range rapid.SliceOfN(gen, 0, 12).Draw(t, "pieces") {
			in.WriteString(p.in)
			out.WriteString(p.out)
		}
		s, want := in.String(), capped(out.String())
		if got := nametext.Clean(s); got != want {
			t.Fatalf("Clean(%+q) = %+q, want %+q", s, got, want)
		}
		if err := nametext.Check(s); (err == nil) != (s == want) {
			t.Fatalf("Check(%+q) = %v", s, err)
		}
	})
}
