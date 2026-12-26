// Package nametext decides which characters a name shown to others may
// hold: a display name or a game's name. It refuses those that cannot be
// seen or that reorder the text around them, so that no name looks blank,
// hides a part of itself or scrambles the line it is shown in. It also limits
// the accents stacked on one letter, so that a name does not spill over the
// lines around it. Length and whitespace are the callers' own rules.
package nametext

import (
	"errors"
	"strings"
	"unicode"
)

var (
	// ErrHidden is returned for a name that holds a character it may not.
	ErrHidden = errors.New("a name holds no hidden character")
	// ErrStacked is returned for a name with more than MaxMarks combining
	// marks on one character.
	ErrStacked = errors.New("a name stacks too many marks on one character")
)

// MaxMarks is the most combining marks one character may carry. Ordinary
// writing needs no more: Vietnamese and Thai use two, pointed Hebrew three.
const MaxMarks = 3

const (
	textStyle  = '\uFE0E' // shows the emoji before it as plain text
	emojiStyle = '\uFE0F' // shows the character before it as an emoji
	joiner     = '\u200D' // makes one emoji of those on either side
	keycap     = '\u20E3' // draws a key round the character before it
)

// Check returns nil for a name that Clean leaves as it is. Otherwise it
// returns ErrHidden if the name holds a hidden character, and ErrStacked if
// its only fault is too many marks.
func Check(name string) error {
	if withoutHidden(name) != name {
		return ErrHidden
	}
	if withoutExcessMarks(name) != name {
		return ErrStacked
	}
	return nil
}

// Clean returns the name without its hidden characters, and without the
// marks past the first MaxMarks on one character. Text in any script, one
// written from right to left included, is kept.
func Clean(name string) string {
	// Hidden characters go first: one between two marks would otherwise
	// split a stack that closes up once it is gone.
	return withoutExcessMarks(withoutHidden(name))
}

// withoutExcessMarks drops every combining mark that follows MaxMarks others
// on the same character. Only marks that take no width of their own count:
// the vowel signs of Hindi or Tamil that do are read as characters.
func withoutExcessMarks(name string) string {
	marks := 0
	return strings.Map(func(r rune) rune {
		switch {
		case r == textStyle || r == emojiStyle:
			// Unicode files these with the marks, and they draw nothing.
			return r
		case !unicode.In(r, unicode.Mn, unicode.Me):
			marks = 0
			return r
		}
		marks++
		if marks > MaxMarks {
			return -1
		}
		return r
	}, name)
}

// withoutHidden returns the name without its hidden characters.
//
// Ordinary emoji are written with three characters that are hidden
// elsewhere, so each is kept where an emoji needs it: a style selector after
// a symbol or in a keycap, and a joiner between two emoji.
func withoutHidden(name string) string {
	// The characters that are never allowed go first, so that those an emoji
	// may hold are judged by the neighbours they end up with.
	runes := []rune(strings.Map(func(r rune) rune {
		if hidden(r) && r != textStyle && r != emojiStyle && r != joiner {
			return -1
		}
		return r
	}, name))
	kept := make([]rune, 0, len(runes))
	for i, r := range runes {
		var before, after rune
		if len(kept) > 0 {
			before = kept[len(kept)-1]
		}
		if i+1 < len(runes) {
			after = runes[i+1]
		}
		switch r {
		case textStyle, emojiStyle:
			inKeycap := r == emojiStyle && keycapBase(before) && after == keycap
			if !symbol(before) && !inKeycap {
				continue
			}
		case joiner:
			if !endsEmoji(before) || !symbol(after) {
				continue
			}
		}
		kept = append(kept, r)
	}
	return string(kept)
}

// hidden reports whether a character is one that a reader does not see, or
// that acts on the text around it.
func hidden(r rune) bool {
	switch r {
	case '\u2800', '\U0001D159':
		// The empty Braille pattern and the null notehead: Unicode calls them
		// visible symbols, and they are drawn as nothing.
		return true
	}
	if unicode.Is(unicode.Prepended_Concatenation_Mark, r) {
		// Signs written before a number, mostly Arabic: Unicode files them
		// with the format characters below, and they are drawn.
		return false
	}
	return unicode.In(r,
		unicode.Cc, // control characters
		unicode.Cf, // direction changers, zero-width characters, tags
		unicode.Zl, // the line separator
		unicode.Zp, // the paragraph separator
		unicode.Other_Default_Ignorable_Code_Point, // blank letters
		unicode.Variation_Selector,
	)
}

// symbol reports whether a character may be an emoji by itself. It takes in
// symbols that are not emoji, which does no harm: the standard library has
// no table of emoji.
func symbol(r rune) bool {
	switch r {
	case '©', '®', '‼', '⁉', 'ℹ', '〰', '〽':
		// Emoji outside the ranges below.
		return true
	}
	return r >= 0x2000 && unicode.In(r, unicode.So, unicode.Sm)
}

// endsEmoji reports whether a character may be the last of an emoji: the
// emoji itself, its style or its skin tone.
func endsEmoji(r rune) bool {
	return symbol(r) || r == textStyle || r == emojiStyle || (r >= 0x1F3FB && r <= 0x1F3FF)
}

// keycapBase reports whether a character has a keycap emoji.
func keycapBase(r rune) bool {
	return (r >= '0' && r <= '9') || r == '#' || r == '*'
}
