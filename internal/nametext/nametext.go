// Package nametext decides which characters a name shown to others may
// hold: a display name or a game's name. It refuses those that cannot be
// seen or that reorder the text around them, so that no name looks blank,
// hides a part of itself or scrambles the line it is shown in. Length and
// whitespace are the callers' own rules.
package nametext

import (
	"errors"
	"strings"
	"unicode"
)

// ErrHidden is returned for a name that holds a character it may not.
var ErrHidden = errors.New("a name holds no hidden character")

const (
	textStyle  = '\uFE0E' // shows the emoji before it as plain text
	emojiStyle = '\uFE0F' // shows the character before it as an emoji
	joiner     = '\u200D' // makes one emoji of those on either side
	keycap     = '\u20E3' // draws a key round the character before it
)

// Check returns ErrHidden if the name holds a character that Clean removes.
func Check(name string) error {
	if Clean(name) != name {
		return ErrHidden
	}
	return nil
}

// Clean returns the name without its hidden characters. Text in any script,
// one written from right to left included, is kept.
//
// Ordinary emoji are written with three characters that are hidden
// elsewhere, so each is kept where an emoji needs it: a style selector after
// a symbol or in a keycap, and a joiner between two emoji.
func Clean(name string) string {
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
