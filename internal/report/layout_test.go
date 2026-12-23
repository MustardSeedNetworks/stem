// SPDX-License-Identifier: BUSL-1.1

package report_test

import (
	"encoding/binary"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/digitorus/pdf"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/sfnt"

	"github.com/MustardSeedNetworks/stem/internal/report"
)

// asciiGlyphs is the character each glyph of the report's fonts draws. The two
// fonts number them alike.
func asciiGlyphs(t *testing.T) map[sfnt.GlyphIndex]rune {
	t.Helper()
	font, err := sfnt.Parse(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	glyphs := map[sfnt.GlyphIndex]rune{}
	for r := ' '; r <= '~'; r++ {
		index, indexErr := font.GlyphIndex(nil, r)
		if indexErr != nil {
			t.Fatal(indexErr)
		}
		glyphs[index] = r
	}
	return glyphs
}

// pageLines is the ASCII text of each line of each page, without the spaces
// between words. The cells of a table row are one line.
func pageLines(t *testing.T, doc report.Document) [][]string {
	t.Helper()
	data, err := report.Render(doc)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := pdf.NewReader(strings.NewReader(string(data)), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	glyphs := asciiGlyphs(t)
	pages := make([][]string, reader.NumPage())
	for i := range pages {
		var codes []byte
		var heights []float64
		for _, piece := range reader.Page(i + 1).Content().Text {
			codes = append(codes, piece.S...)
			for range len(piece.S) {
				heights = append(heights, piece.Y)
			}
		}
		line, height := "", math.NaN()
		for at := 0; at+1 < len(codes); at += 2 {
			if heights[at] != height && line != "" {
				pages[i] = append(pages[i], line)
				line = ""
			}
			height = heights[at]
			if r, ok := glyphs[sfnt.GlyphIndex(binary.BigEndian.Uint16(codes[at:]))]; ok && r != ' ' {
				line += string(r)
			}
		}
		pages[i] = append(pages[i], line)
	}
	return pages
}

// pageTexts is the whole of each page of pageLines.
func pageTexts(t *testing.T, doc report.Document) []string {
	t.Helper()
	var pages []string
	for _, lines := range pageLines(t, doc) {
		pages = append(pages, strings.Join(lines, ""))
	}
	return pages
}

func pageOf(t *testing.T, pages []string, text string) int {
	t.Helper()
	for i, page := range pages {
		if strings.Contains(page, text) {
			return i
		}
	}
	t.Fatalf("%q is on no page of %q", text, pages)
	return -1
}

func filler(lines int) report.Section {
	return report.Section{Heading: "Filler", Paragraphs: []string{strings.Repeat("line\n", lines)}}
}

// Whatever comes before them, the last two sections share a page.
func TestSignatureStaysWithTheSectionBeforeIt(t *testing.T) {
	t.Parallel()
	for lines := 1; lines <= 60; lines++ {
		doc := sampleDocument()
		doc.Sections = []report.Section{
			filler(lines),
			{Heading: "Limits", Paragraphs: []string{"one\ntwo\nthree"}},
			{Heading: "Signature", Paragraphs: []string{"four\nfive\nsix"}, WithPrevious: true},
		}
		pages := pageTexts(t, doc)
		if limits, signature := pageOf(t, pages, "Limits"), pageOf(t, pages, "six"); limits != signature {
			t.Fatalf("after %d lines the signature is on page %d and the section before it on %d",
				lines, signature+1, limits+1)
		}
	}
}

func table(rows int) report.Table {
	grid := report.Table{Title: "Measured", Columns: []string{"Step", "Header"}}
	for i := range rows {
		grid.Rows = append(grid.Rows, report.Row{Cells: []string{fmt.Sprintf("row%d.", i), "1"}, Failed: i == 0})
	}
	return grid
}

func TestShortTableStaysOnOnePage(t *testing.T) {
	t.Parallel()
	const rows = 6
	for lines := 1; lines <= 60; lines++ {
		doc := sampleDocument()
		doc.Sections = []report.Section{filler(lines), {Heading: "Test", Tables: []report.Table{table(rows)}}}
		pages := pageTexts(t, doc)
		if first, last := pageOf(t, pages, "Measured"), pageOf(t, pages, "row5."); first != last {
			t.Fatalf("after %d lines the table runs from page %d to %d", lines, first+1, last+1)
		}
	}
}

func TestLongTableRepeatsItsHeader(t *testing.T) {
	t.Parallel()
	const rows = 90
	doc := sampleDocument()
	doc.Sections = []report.Section{{Heading: "Test", Tables: []report.Table{table(rows)}}}
	pages := pageTexts(t, doc)
	if len(pages) < 2 {
		t.Fatalf("%d pages", len(pages))
	}
	for i, page := range pages {
		if strings.Count(page, "Header") != 1 {
			t.Errorf("page %d has %d headers", i+1, strings.Count(page, "Header"))
		}
	}
	for i := range rows {
		pageOf(t, pages, fmt.Sprintf("row%d.", i))
	}
}

func TestTableRefusesARowOfAnotherLength(t *testing.T) {
	t.Parallel()
	doc := sampleDocument()
	doc.Sections[0].Tables = []report.Table{{Columns: []string{"a", "b"}, Rows: []report.Row{{Cells: []string{"1"}}}}}
	if _, err := report.Render(doc); err == nil {
		t.Error("a row with a missing cell was drawn")
	}
}

func TestVerdictIsAlwaysInWords(t *testing.T) {
	t.Parallel()
	for outcome, label := range map[report.Outcome]string{
		report.Pass: "PASS", report.Fail: "FAIL", report.Inconclusive: "INCONCLUSIVE",
	} {
		doc := sampleDocument()
		doc.Verdict = &report.Verdict{Outcome: outcome, Label: label, Reason: "Because."}
		pages := pageTexts(t, doc)
		if pageOf(t, pages, label) != 0 || pageOf(t, pages, "Because.") != 0 {
			t.Errorf("the first page does not say %s", label)
		}
	}
}

// Ten columns leave little room, and a word broken across lines reads badly.
func TestColumnsKeepTheirWordsWhole(t *testing.T) {
	t.Parallel()
	doc := sampleDocument()
	columns := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "Resultado"}
	cells := []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "Inconclusive"}
	doc.Sections = []report.Section{{Heading: "Test", Tables: []report.Table{{
		Columns: columns, Rows: []report.Row{{Cells: cells}},
	}}}}
	lines := pageLines(t, doc)[0]
	for _, word := range []string{"Resultado", "Inconclusive"} {
		if !slices.ContainsFunc(lines, func(line string) bool { return strings.Contains(line, word) }) {
			t.Errorf("%s is broken across lines: %q", word, lines)
		}
	}
}

// However long the reason, all of it is on a page, above the footer.
func TestLongVerdictGoesOnToTheNextPage(t *testing.T) {
	t.Parallel()
	const lines = 150
	var reason strings.Builder
	for i := range lines {
		fmt.Fprintf(&reason, "reason%d.\n", i)
	}
	doc := sampleDocument()
	doc.Verdict = &report.Verdict{Outcome: report.Fail, Label: "FAIL", Reason: strings.TrimSpace(reason.String())}
	pages := pageLines(t, doc)
	next := 0
	for _, page := range pages {
		for _, line := range page {
			if line == fmt.Sprintf("reason%d.", next) {
				next++
			}
		}
		if last := page[len(page)-1]; strings.HasPrefix(last, "reason") {
			t.Errorf("a reason is below the footer: %q", last)
		}
	}
	if next != lines || len(pages) < 3 {
		t.Errorf("%d of %d reasons in order on %d pages", next, lines, len(pages))
	}
}
