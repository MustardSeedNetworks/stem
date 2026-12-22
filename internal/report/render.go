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
	subtitleSize  = 11.0
	headingSize   = 12.5
	bodySize      = 9.5
	footerSize    = 8.0
	lineSpacing   = 1.4
	sectionGap    = 16.0
	paragraphGap  = 4.0
	ruleWidth     = 0.6
	ruleGap       = 5.0
	keepWithLines = 3 // Lines that must fit under a heading for it to stay on the page.
)

type color struct{ r, g, b uint8 }

func ink() color   { return color{0x1f, 0x29, 0x37} }
func muted() color { return color{0x5b, 0x65, 0x73} }
func rule() color  { return color{0xd0, 0xd5, 0xdc} }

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
	if err = c.title(doc.Title, doc.Subtitle); err != nil {
		return nil, err
	}
	for _, section := range doc.Sections {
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
	option := gopdf.TtfOption{OnGlyphNotFound: func(r rune) {
		if !slices.Contains(c.missing, r) {
			c.missing = append(c.missing, r)
		}
	}}
	fonts := []struct {
		name string
		data []byte
	}{{regular, goregular.TTF}, {bold, gobold.TTF}}
	for _, font := range fonts {
		if err := c.pdf.AddTTFFontDataWithOption(font.name, font.data, option); err != nil {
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
	if c.y+height > c.page.H-margin-footerHeight {
		c.newPage()
	}
}

func (c *canvas) font(name string, size float64, ink color) error {
	c.pdf.SetTextColor(ink.r, ink.g, ink.b)
	return c.pdf.SetFont(name, "", size)
}

func (c *canvas) put(x, y float64, text string) error {
	c.pdf.SetXY(x, y)
	return c.pdf.Cell(nil, text)
}

// wrap breaks text into lines that fit width in the current font. A word too
// long for a line is broken inside the word.
func (c *canvas) wrap(text string, width float64) ([]string, error) {
	var lines []string
	for paragraph := range strings.SplitSeq(norm.NFC.String(text), "\n") {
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

func (c *canvas) line() {
	r := rule()
	c.pdf.SetStrokeColor(r.r, r.g, r.b)
	c.pdf.SetLineWidth(ruleWidth)
	c.pdf.Line(margin, c.y, c.page.W-margin, c.y)
}

func (c *canvas) title(title, subtitle string) error {
	if err := c.font(bold, titleSize, ink()); err != nil {
		return err
	}
	if err := c.text(title, titleSize); err != nil {
		return err
	}
	if subtitle == "" {
		return nil
	}
	if err := c.font(regular, subtitleSize, muted()); err != nil {
		return err
	}
	return c.text(subtitle, subtitleSize)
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
	for _, field := range section.Fields {
		if err := c.field(field); err != nil {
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
		if err := c.put(margin, y, norm.NFC.String(doc.Footer)); err != nil {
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
