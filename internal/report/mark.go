// SPDX-License-Identifier: BUSL-1.1

package report

import "github.com/signintech/gopdf"

// The Stem mark, drawn from ui/public/favicon.svg: a tile 64 units a side.
const (
	markUnits    = 64.0
	markHeight   = 26.0
	markTextSize = 11.0
	markGap      = 8.0
	markBelow    = 14.0
	markRadius   = 12.0
	barRadius    = 2.0
	cornerPoints = 12
	chevronWidth = 3.0
	chevronHalf  = 6.0
	markCenter   = 32.0
)

func markTile() color    { return color{0x15, 0x65, 0xc0} }
func markFigure() color  { return color{0xfa, 0xfa, 0xf7} }
func markChevron() color { return color{0x2d, 0x81, 0xe1} }

// mark draws the Stem mark with the product name beside it.
func (c *canvas) mark(product string) error {
	const scale = markHeight / markUnits
	at := func(x, y float64) gopdf.Point { return gopdf.Point{X: margin + x*scale, Y: c.y + y*scale} }
	bar := func(x, y, width, height, radius float64, with color) error {
		c.pdf.SetFillColor(with.r, with.g, with.b)
		from, to := at(x, y), at(x+width, y+height)
		return c.pdf.Rectangle(from.X, from.Y, to.X, to.Y, "F", radius*scale, cornerPoints)
	}
	if err := bar(0, 0, markUnits, markUnits, markRadius, markTile()); err != nil {
		return err
	}
	if err := bar(28, 14, 8, 36, barRadius, markFigure()); err != nil {
		return err
	}
	if err := bar(18, 52, 28, 6, barRadius, markFigure()); err != nil {
		return err
	}
	c.pdf.Polygon([]gopdf.Point{at(markCenter, 6), at(50, 22), at(14, 22)}, "F")

	chevron := markChevron()
	c.pdf.SetStrokeColor(chevron.r, chevron.g, chevron.b)
	c.pdf.SetLineWidth(chevronWidth * scale)
	for _, peak := range []float64{36, 28, 20} {
		top := at(markCenter, peak)
		for _, side := range []float64{-chevronHalf, chevronHalf} {
			end := at(markCenter+side, peak+chevronHalf)
			c.pdf.Line(end.X, end.Y, top.X, top.Y)
		}
	}

	if err := c.font(bold, markTextSize, ink()); err != nil {
		return err
	}
	if err := c.put(margin+markHeight+markGap, c.y+(markHeight-markTextSize)/2, product); err != nil {
		return err
	}
	c.y += markHeight + markBelow
	return nil
}
