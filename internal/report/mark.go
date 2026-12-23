// SPDX-License-Identifier: BUSL-1.1

package report

import "github.com/signintech/gopdf"

// The Stem mark, drawn from ui/public/favicon.svg: a tile 64 units a side.
const (
	markUnits    = 64.0
	markHeight   = 26.0
	markTextSize = 11.0
	markGap      = 8.0
	markTextDrop = (markHeight - markTextSize) / 2
	markBelow    = 14.0
	cornerPoints = 12
	chevronWidth = 3.0
	chevronHalf  = 6.0
	markCenter   = 32.0
)

func markTile() color    { return color{0x15, 0x65, 0xc0} }
func markFigure() color  { return color{0xfa, 0xfa, 0xf7} }
func markChevron() color { return color{0x2d, 0x81, 0xe1} }

// bar is a rounded rectangle of the mark, in its units.
type bar struct {
	x, y, width, height, radius float64

	with color
}

// markBars are the tile, the stem and the ground it stands on, back to front.
func markBars() []bar {
	return []bar{
		{0, 0, markUnits, markUnits, 12, markTile()},
		{28, 14, 8, 36, 2, markFigure()},
		{18, 52, 28, 6, 2, markFigure()},
	}
}

// markHead is the arrow head at the top of the stem.
func markHead() [][2]float64 { return [][2]float64{{32, 6}, {50, 22}, {14, 22}} }

// mark draws the Stem mark with the product name beside it.
func (c *canvas) mark(product string) error {
	const scale = markHeight / markUnits
	at := func(x, y float64) gopdf.Point { return gopdf.Point{X: margin + x*scale, Y: c.y + y*scale} }
	for _, b := range markBars() {
		c.pdf.SetFillColor(b.with.r, b.with.g, b.with.b)
		from, to := at(b.x, b.y), at(b.x+b.width, b.y+b.height)
		if err := c.pdf.Rectangle(from.X, from.Y, to.X, to.Y, "F", b.radius*scale, cornerPoints); err != nil {
			return err
		}
	}
	var head []gopdf.Point
	for _, corner := range markHead() {
		head = append(head, at(corner[0], corner[1]))
	}
	c.pdf.Polygon(head, "F")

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
	if err := c.put(margin+markHeight+markGap, c.y+markTextDrop, product); err != nil {
		return err
	}
	c.y += markHeight + markBelow
	return nil
}
