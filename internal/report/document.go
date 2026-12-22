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
	Paper Paper
	// Product is printed beside the Stem mark at the top of the first page.
	Product  string
	Title    string
	Subtitle string
	Creator  string // The program and version, for the file's properties.
	Created  time.Time
	// Verdict is the whole report's, in a banner under the title.
	Verdict  *Verdict
	Sections []Section
	// PageLabel gives the page number line, such as "Page 1 of 3".
	PageLabel func(page, pages int) string
	// Footer is printed at the bottom left of every page.
	Footer string
}

// Section is a heading with, in this order, a verdict, labelled values, tables
// and paragraphs under it.
type Section struct {
	Heading    string
	Verdict    *Verdict
	Fields     []Field
	Tables     []Table
	Paragraphs []string
	// WithPrevious keeps the section on the page of the one before it, so a
	// signature never stands alone.
	WithPrevious bool
}

// Outcome is how a verdict is drawn. The words always say it too: a report may
// be printed without color.
type Outcome int

// The outcomes. The zero value is not a pass, so one left unset never looks
// like one.
const (
	Inconclusive Outcome = iota
	Pass
	Fail
)

// Verdict is an outcome, in words, and the reason for it.
type Verdict struct {
	Outcome Outcome
	Label   string
	Reason  string
}

// Table is a grid with a header row, kept on one page if it fits on one and
// repeating the header if not. The first column holds names and is aligned
// left; the rest hold figures and are aligned right.
type Table struct {
	Title   string
	Columns []string
	Rows    []Row
}

// Row is one line of a table. The last cell of a failed row, its result, is
// drawn as a failure.
type Row struct {
	Cells  []string
	Failed bool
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
