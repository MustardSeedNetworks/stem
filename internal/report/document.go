// SPDX-License-Identifier: BUSL-1.1

// Package report renders test reports as PDF files, signs them with this
// Stem's own key and checks the signature on a report it is given.
//
// The signature proves that the file has not changed since the Stem holding
// the key signed it. It does not prove the measurement, or who ran the test.
package report

import (
	"fmt"
	"time"
)

// Paper is a page size, Letter unless set.
type Paper int

// The page sizes a report can use.
const (
	Letter Paper = iota
	A4
)

// Document is what a report shows, in reading order. Every string is printed as
// given, so the caller supplies them in the report's language.
type Document struct {
	Paper    Paper
	Title    string
	Subtitle string
	Creator  string // The program and version, for the file's properties.
	Created  time.Time
	Sections []Section
	// PageLabel gives the page number line, such as "Page 1 of 3".
	PageLabel func(page, pages int) string
	// Footer is printed at the bottom left of every page.
	Footer string
}

// Section is a heading with labelled values and then paragraphs under it.
type Section struct {
	Heading    string
	Fields     []Field
	Paragraphs []string
}

// Field is one labelled value.
type Field struct {
	Label string
	Value string
}

// UnprintableError reports characters the report's fonts cannot show. A report
// is refused rather than signed with characters missing from it.
type UnprintableError struct {
	Characters []rune
}

func (e *UnprintableError) Error() string {
	return fmt.Sprintf("the report fonts cannot show %q", string(e.Characters))
}
