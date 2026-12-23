// SPDX-License-Identifier: BUSL-1.1

package report

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/signintech/gopdf"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/text/unicode/norm"
)

const (
	regular = "regular"
	bold    = "bold"
)

// Sizes and distances, in points.
const (
	margin        = 48.0
	footerHeight  = 36.0
	labelWidth    = 150.0
	columnGap     = 12.0
	titleSize     = 20.0
	headingSize   = 12.5
	bodySize      = 9.5
	footerSize    = 8.0
	lineSpacing   = 1.4
	bodyLine      = bodySize * lineSpacing
	sectionGap    = 14.0
	paragraphGap  = 4.0
	ruleWidth     = 0.6
	ruleGap       = 5.0
	keepWithLines = 3 // Lines that must fit under a heading for it to stay on the page.
	bannerSize    = 15.0
	badgeSize     = 10.0
	bannerPad     = 9.0
	badgePad      = 5.0
	barWidth      = 4.0
	verdictGap    = 10.0
	tableSize     = 8.5
	tableGap      = 7.0
	cellPad       = 4.0
	cellPads      = 2 * cellPad
	firstColumn   = 1.6 // Width of a table's first column against the others.
)

type color struct{ r, g, b uint8 }

func ink() color   { return color{0x1f, 0x29, 0x37} }
func muted() color { return color{0x5b, 0x65, 0x73} }
func rule() color  { return color{0xd0, 0xd5, 0xdc} }
func shade() color { return color{0xf3, 0xf5, 0xf8} }

// colors are an outcome's ink and the tint behind it.
func (o Outcome) colors() (color, color) {
	switch o {
	case Pass:
		return color{0x16, 0x65, 0x34}, color{0xe9, 0xf6, 0xee}
	case Fail:
		return color{0xb4, 0x23, 0x18}, color{0xfd, 0xed, 0xeb}
	case Inconclusive:
	}
	return color{0x8a, 0x4b, 0x08}, color{0xfd, 0xf3, 0xe1}
}

// canvas lays text out down a page and starts the next page when one is full.
type canvas struct {
	pdf     *gopdf.GoPdf
	page    gopdf.Rect
	y       float64
	missing []rune
}

// Render lays doc out as an unsigned PDF with its fonts embedded.
func Render(doc Document) ([]byte, error) {
	c, err := newCanvas(doc)
	if err != nil {
		return nil, err
	}
	if err = c.mark(doc.Product); err != nil {
		return nil, err
	}
	if err = c.title(doc.Title); err != nil {
		return nil, err
	}
	if doc.Verdict != nil {
		c.y += verdictGap
		if err = c.verdict(*doc.Verdict, bannerSize, bannerPad); err != nil {
			return nil, err
		}
	}
	for i, section := range doc.Sections {
		if i+1 < len(doc.Sections) && doc.Sections[i+1].WithPrevious {
			if err = c.keepTogether(doc, section, doc.Sections[i+1]); err != nil {
				return nil, err
			}
		}
		if err = c.section(section); err != nil {
			return nil, fmt.Errorf("section %q: %w", section.Heading, err)
		}
	}
	if err = c.footers(doc); err != nil {
		return nil, err
	}
	if len(c.missing) > 0 {
		return nil, &UnprintableError{Characters: c.missing}
	}
	return c.pdf.GetBytesPdfReturnErr()
}

func newCanvas(doc Document) (*canvas, error) {
	c := &canvas{pdf: &gopdf.GoPdf{}, page: *gopdf.PageSizeLetter}
	if doc.Paper == A4 {
		c.page = *gopdf.PageSizeA4
	}
	c.pdf.Start(gopdf.Config{PageSize: c.page})
	c.pdf.SetInfo(gopdf.PdfInfo{
		Title:        norm.NFC.String(doc.Title),
		Creator:      doc.Creator,
		Producer:     doc.Creator,
		CreationDate: doc.Created,
	})
	fonts := []struct {
		name string
		data []byte
	}{{regular, goregular.TTF}, {bold, gobold.TTF}}
	for _, font := range fonts {
		if err := c.pdf.AddTTFFontDataWithOption(
			font.name,
			font.data,
			gopdf.TtfOption{OnGlyphNotFound: c.noteMissing},
		); err != nil {
			return nil, fmt.Errorf("load the %s font: %w", font.name, err)
		}
	}
	c.newPage()
	return c, nil
}

func (c *canvas) newPage() {
	c.pdf.AddPage()
	c.y = margin
}

func (c *canvas) width() float64 { return c.page.W - 2*margin }

// room starts a new page unless height still fits on this one.
func (c *canvas) room(height float64) {
	if c.y+height > c.bottom() {
		c.newPage()
	}
}

// bottom is where a page's text ends, above its footer.
func (c *canvas) bottom() float64 { return c.page.H - margin - footerHeight }

func (c *canvas) font(name string, size float64, ink color) error {
	c.pdf.SetTextColor(ink.r, ink.g, ink.b)
	return c.pdf.SetFont(name, "", size)
}

// put prints one line of text. What cannot be shown is noted, and fails the
// report at its end.
func (c *canvas) put(x, y float64, text string) error {
	text = norm.NFC.String(text)
	c.noteHidden(text)
	c.pdf.SetXY(x, y)
	return c.pdf.Cell(nil, text)
}

// noteHidden notes the characters of text that show nothing. The font library
// notes those it has no glyph for.
func (c *canvas) noteHidden(text string) {
	for _, r := range text {
		if !shows(r) {
			c.noteMissing(r)
		}
	}
}

func (c *canvas) noteMissing(r rune) {
	if !slices.Contains(c.missing, r) {
		c.missing = append(c.missing, r)
	}
}

// wrap breaks text into lines that fit width in the current font. A word too
// long for a line is broken inside the word.
func (c *canvas) wrap(text string, width float64) ([]string, error) {
	var lines []string
	for paragraph := range strings.SplitSeq(norm.NFC.String(text), "\n") {
		c.noteHidden(paragraph)
		if strings.TrimSpace(paragraph) == "" {
			lines = append(lines, "")
			continue
		}
		wrapped, err := c.pdf.SplitTextWithWordWrap(paragraph, width)
		if err != nil {
			return nil, err
		}
		lines = append(lines, wrapped...)
	}
	return lines, nil
}

// text prints wrapped text across the page in the current font.
func (c *canvas) text(text string, size float64) error {
	lines, err := c.wrap(text, c.width())
	if err != nil {
		return err
	}
	for _, line := range lines {
		c.room(size * lineSpacing)
		if err = c.put(margin, c.y, line); err != nil {
			return err
		}
		c.y += size * lineSpacing
	}
	return nil
}

// keepTogether starts a new page for the sections if they fit on one page but
// not on what is left of this one.
func (c *canvas) keepTogether(doc Document, sections ...Section) error {
	trial, err := newCanvas(doc)
	if err != nil {
		return err
	}
	for _, section := range sections {
		if err = trial.section(section); err != nil {
			return err
		}
	}
	if trial.pdf.GetNumberOfPages() == 1 {
		c.room(trial.y - margin)
	}
	return nil
}

func (c *canvas) line() {
	r := rule()
	c.pdf.SetStrokeColor(r.r, r.g, r.b)
	c.pdf.SetLineWidth(ruleWidth)
	c.pdf.Line(margin, c.y, c.page.W-margin, c.y)
}

func (c *canvas) title(title string) error {
	if err := c.font(bold, titleSize, ink()); err != nil {
		return err
	}
	return c.text(title, titleSize)
}

func (c *canvas) section(section Section) error {
	c.y += sectionGap
	c.room(headingSize*lineSpacing + ruleGap + keepWithLines*bodySize*lineSpacing)
	if err := c.font(bold, headingSize, ink()); err != nil {
		return err
	}
	if err := c.text(section.Heading, headingSize); err != nil {
		return err
	}
	c.line()
	c.y += ruleGap
	if section.Verdict != nil {
		if err := c.verdict(*section.Verdict, badgeSize, badgePad); err != nil {
			return err
		}
		c.y += ruleGap
	}
	for _, field := range section.Fields {
		if err := c.field(field); err != nil {
			return err
		}
	}
	for _, table := range section.Tables {
		if err := c.table(table); err != nil {
			return err
		}
	}
	if err := c.font(regular, bodySize, ink()); err != nil {
		return err
	}
	for _, paragraph := range section.Paragraphs {
		c.y += paragraphGap
		if err := c.text(paragraph, bodySize); err != nil {
			return err
		}
	}
	return nil
}

// field prints a label and its value side by side, each wrapped in its column.
func (c *canvas) field(field Field) error {
	if err := c.font(regular, bodySize, ink()); err != nil {
		return err
	}
	labels, err := c.wrap(field.Label, labelWidth)
	if err != nil {
		return err
	}
	values, err := c.wrap(field.Value, c.width()-labelWidth-columnGap)
	if err != nil {
		return err
	}
	for i := range max(len(labels), len(values)) {
		c.room(bodySize * lineSpacing)
		if i < len(labels) {
			c.setInk(muted())
			if err = c.put(margin, c.y, labels[i]); err != nil {
				return err
			}
		}
		if i < len(values) {
			c.setInk(ink())
			if err = c.put(margin+labelWidth+columnGap, c.y, values[i]); err != nil {
				return err
			}
		}
		c.y += bodySize * lineSpacing
	}
	return nil
}

// verdict draws the outcome as a tinted box: the label, then the reason. A
// reason too long for the page goes on in a box on the next.
func (c *canvas) verdict(verdict Verdict, size, pad float64) error {
	strong, tint := verdict.Outcome.colors()
	if err := c.font(regular, bodySize, ink()); err != nil {
		return err
	}
	var reason []string
	if verdict.Reason != "" {
		var err error
		if reason, err = c.wrap(verdict.Reason, c.width()-barWidth-2*pad); err != nil {
			return err
		}
	}
	c.room(2*pad + size*lineSpacing + float64(min(len(reason), keepWithLines))*bodyLine)
	label := size * lineSpacing
	fits := int((c.bottom() - c.y - 2*pad - label) / bodyLine)
	part := reason[:min(len(reason), fits)]
	c.box(part, label, pad, strong, tint)
	if err := c.font(bold, size, strong); err != nil {
		return err
	}
	if err := c.put(margin+barWidth+pad, c.y+pad, verdict.Label); err != nil {
		return err
	}
	if err := c.boxLines(part, label, pad); err != nil {
		return err
	}
	for reason = reason[len(part):]; len(reason) > 0; reason = reason[len(part):] {
		c.newPage()
		part = reason[:min(len(reason), int((c.bottom()-c.y-2*pad)/bodyLine))]
		c.box(part, 0, pad, strong, tint)
		if err := c.boxLines(part, 0, pad); err != nil {
			return err
		}
	}
	return nil
}

// box is the tint of a verdict behind lines of reason, below a label of the
// given height.
func (c *canvas) box(lines []string, label, pad float64, strong, tint color) {
	height := 2*pad + label + float64(len(lines))*bodyLine
	c.fill(margin, c.y, c.width(), height, tint)
	c.fill(margin, c.y, barWidth, height, strong)
}

// boxLines prints the lines in their box and moves below it.
func (c *canvas) boxLines(lines []string, label, pad float64) error {
	if err := c.font(regular, bodySize, ink()); err != nil {
		return err
	}
	for i, line := range lines {
		if err := c.put(margin+barWidth+pad, c.y+pad+label+float64(i)*bodyLine, line); err != nil {
			return err
		}
	}
	c.y += 2*pad + label + float64(len(lines))*bodyLine
	return nil
}

func (c *canvas) fill(x, y, width, height float64, with color) {
	c.pdf.SetFillColor(with.r, with.g, with.b)
	c.pdf.RectFromUpperLeftWithStyle(x, y, width, height, "F")
}

// table draws the grid.
func (c *canvas) table(table Table) error {
	c.y += tableGap
	header := Row{Cells: table.Columns}
	for _, row := range table.Rows {
		if len(row.Cells) != len(table.Columns) {
			return fmt.Errorf("a table row has %d cells for %d columns", len(row.Cells), len(table.Columns))
		}
	}
	widths, err := c.columnWidths(table)
	if err != nil {
		return err
	}
	whole, err := c.rowHeight(header, widths, bold)
	if err != nil {
		return err
	}
	if table.Title != "" {
		whole += bodySize*lineSpacing + cellPad
	}
	for _, row := range table.Rows {
		height, heightErr := c.rowHeight(row, widths, regular)
		if heightErr != nil {
			return heightErr
		}
		whole += height
	}
	// A table longer than a page starts here only if a few rows of it fit.
	if whole > c.page.H-2*margin-footerHeight {
		whole = (keepWithLines + 1) * (tableSize*lineSpacing + cellPads)
	}
	c.room(whole)
	if table.Title != "" {
		if err = c.font(bold, bodySize, ink()); err != nil {
			return err
		}
		if err = c.text(table.Title, bodySize); err != nil {
			return err
		}
		c.y += cellPad
	}
	if err = c.row(header, widths, bold); err != nil {
		return err
	}
	for _, row := range table.Rows {
		if err = c.bodyRow(header, row, widths); err != nil {
			return err
		}
	}
	return nil
}

// bodyRow draws a row, under the header again when it starts a page.
func (c *canvas) bodyRow(header, row Row, widths []float64) error {
	height, err := c.rowHeight(row, widths, regular)
	if err != nil {
		return err
	}
	pages := c.pdf.GetNumberOfPages()
	c.room(height)
	if c.pdf.GetNumberOfPages() > pages {
		if err = c.row(header, widths, bold); err != nil {
			return err
		}
	}
	return c.row(row, widths, regular)
}

// columnWidths shares the page's width out, the first column having more of it
// for its names. A column is at least as wide as its longest word, at the cost
// of the columns with room to spare, so no word is broken while one has any.
func (c *canvas) columnWidths(table Table) ([]float64, error) {
	columns := len(table.Columns)
	needed, err := c.longestWords(table)
	if err != nil {
		return nil, err
	}
	unit := c.width() / (float64(columns-1) + firstColumn)
	widths := make([]float64, columns)
	var short, spare float64
	for i := range widths {
		widths[i] = unit
		if i == 0 {
			widths[i] = unit * firstColumn
		}
		if gap := needed[i] - widths[i]; gap > 0 {
			short += gap
		} else {
			spare -= gap
		}
	}
	if short == 0 || spare == 0 {
		return widths, nil
	}
	share := min(short, spare)
	for i := range widths {
		if gap := needed[i] - widths[i]; gap > 0 {
			widths[i] += gap * share / short
		} else {
			widths[i] += gap * share / spare
		}
	}
	return widths, nil
}

// longestWords is the width each column needs to keep its words whole. The bold
// font of the header, the wider one, is used for all of them.
func (c *canvas) longestWords(table Table) ([]float64, error) {
	if err := c.font(bold, tableSize, ink()); err != nil {
		return nil, err
	}
	needed := make([]float64, len(table.Columns))
	for _, row := range append([]Row{{Cells: table.Columns}}, table.Rows...) {
		for i, cell := range row.Cells {
			for word := range strings.FieldsSeq(norm.NFC.String(cell)) {
				width, err := c.pdf.MeasureTextWidth(word)
				if err != nil {
					return nil, err
				}
				// A hair more, so that rounding does not break the word after all.
				needed[i] = max(needed[i], width+cellPads+1)
			}
		}
	}
	return needed, nil
}

func (c *canvas) wrapCells(cells []string, widths []float64, name string) ([][]string, int, error) {
	if err := c.font(name, tableSize, ink()); err != nil {
		return nil, 0, err
	}
	wrapped := make([][]string, len(cells))
	tallest := 0
	for i, cell := range cells {
		lines, err := c.wrap(cell, widths[i]-cellPads)
		if err != nil {
			return nil, 0, err
		}
		wrapped[i] = lines
		tallest = max(tallest, len(lines))
	}
	return wrapped, tallest, nil
}

func (c *canvas) rowHeight(row Row, widths []float64, name string) (float64, error) {
	_, lines, err := c.wrapCells(row.Cells, widths, name)
	return float64(lines)*tableSize*lineSpacing + cellPads, err
}

func (c *canvas) row(row Row, widths []float64, name string) error {
	wrapped, lines, err := c.wrapCells(row.Cells, widths, name)
	if err != nil {
		return err
	}
	height := float64(lines)*tableSize*lineSpacing + cellPads
	if name == bold {
		c.fill(margin, c.y, c.width(), height, shade())
	}
	x := margin
	for i, cell := range wrapped {
		if row.Failed && i == len(wrapped)-1 {
			strong, _ := Fail.colors()
			if err = c.font(bold, tableSize, strong); err != nil {
				return err
			}
		}
		if err = c.cell(cell, x, widths[i], i > 0); err != nil {
			return err
		}
		x += widths[i]
	}
	c.y += height
	c.line()
	return nil
}

// cell prints the lines of a table cell from the top of the current row.
func (c *canvas) cell(lines []string, x, width float64, right bool) error {
	for i, line := range lines {
		at := x + cellPad
		if right {
			measured, err := c.pdf.MeasureTextWidth(line)
			if err != nil {
				return err
			}
			at = x + width - cellPad - measured
		}
		if err := c.put(at, c.y+cellPad+float64(i)*tableSize*lineSpacing, line); err != nil {
			return err
		}
	}
	return nil
}

func (c *canvas) setInk(ink color) { c.pdf.SetTextColor(ink.r, ink.g, ink.b) }

// footers numbers the pages, which needs their count, so it runs last.
func (c *canvas) footers(doc Document) error {
	if doc.PageLabel == nil {
		return errors.New("the document has no page label")
	}
	pages := c.pdf.GetNumberOfPages()
	y := c.page.H - margin
	for page := 1; page <= pages; page++ {
		if err := c.pdf.SetPage(page); err != nil {
			return err
		}
		if err := c.font(regular, footerSize, muted()); err != nil {
			return err
		}
		if err := c.put(margin, y, doc.Footer); err != nil {
			return err
		}
		label := doc.PageLabel(page, pages)
		width, err := c.pdf.MeasureTextWidth(label)
		if err != nil {
			return err
		}
		if err = c.put(c.page.W-margin-width, y, label); err != nil {
			return err
		}
	}
	return nil
}
