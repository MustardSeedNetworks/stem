// SPDX-License-Identifier: BUSL-1.1

package report

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/text/unicode/norm"
)

// UnprintableError reports a text with characters a report cannot show. A
// report is refused rather than signed with characters missing from it. Error
// gives only their number, because the text may be a person's or a customer's
// name and errors are logged.
type UnprintableError struct {
	Characters []rune
}

func (e *UnprintableError) Error() string {
	return fmt.Sprintf("the text has %d different characters that a report cannot show", len(e.Characters))
}

// Unprintable is the characters of text, each once, that a report cannot show:
// those its fonts lack, and those that show nothing but move or hide the text
// around them, such as a line break or a change of direction.
func Unprintable(text string) []rune {
	var found []rune
	for _, r := range norm.NFC.String(text) {
		if !printable(r) && !slices.Contains(found, r) {
			found = append(found, r)
		}
	}
	return found
}

// Escape is text with each character of [Unprintable] written as its code, such
// as \u{987e}, and is printable.
func Escape(text string) string {
	var b strings.Builder
	for _, r := range norm.NFC.String(text) {
		if printable(r) {
			b.WriteRune(r)
			continue
		}
		fmt.Fprintf(&b, "\\u{%x}", r)
	}
	return b.String()
}

func printable(r rune) bool {
	if r >= ' ' && r <= '~' {
		return true
	}
	return shows(r) && inFonts(r)
}

// shows reports whether r is drawn at all, and is not a character that moves or
// hides the text around it.
func shows(r rune) bool { return unicode.IsPrint(r) || r == '\u00a0' }

// inFonts reports whether both of the report's fonts can draw r.
func inFonts(r rune) bool {
	for _, data := range [][]byte{goregular.TTF, gobold.TTF} {
		font, err := sfnt.Parse(data)
		if err != nil {
			return false
		}
		if index, indexErr := font.GlyphIndex(nil, r); indexErr != nil || index == 0 {
			return false
		}
	}
	return true
}
