// SPDX-License-Identifier: MIT

package samplepicture

import (
	"image"
	"image/color"
	"math"
)

// Slip is what a receipt says.
type Slip struct {
	Shop, When string
	Items      []Item
	Total      string
}

// Item is one line of a receipt.
type Item struct{ Name, Amount string }

// SlipWidth and SlipHeight are the size of a receipt in pixels.
const (
	SlipWidth  = 480
	SlipHeight = 720
)

const (
	slipEdge  = 36
	slipItems = 190 // the line the first item stands on
	slipStep  = 42
)

var (
	paper = rgb(0xfaf8f2)
	ink   = rgb(0x26262b)
	faint = rgb(0x6b6b74)
)

// Receipt draws a till receipt. It has room for eight items.
func Receipt(s Slip) []byte {
	c := newSheet(SlipWidth, SlipHeight, 12, paper)
	c.centred(large, s.Shop, SlipWidth/2, 78, ink)
	c.centred(small, s.When, SlipWidth/2, 116, faint)
	c.dashes(142)
	y := slipItems
	for _, item := range s.Items {
		c.pair(small, item.Name, item.Amount, y)
		y += slipStep
	}
	c.dashes(y - 16)
	c.pair(large, "Total", s.Total, y+34)
	c.centred(small, "Paid by card", SlipWidth/2, y+84, faint)
	c.centred(small, "Thank you!", SlipWidth/2, SlipHeight-40, faint)
	return c.file()
}

// pair writes a name at the left and an amount at the right of one line.
func (c canvas) pair(s style, name, amount string, y int) {
	c.text(s, name, slipEdge, y, ink)
	c.text(s, amount, SlipWidth-slipEdge-s.width(amount), y, ink)
}

func (c canvas) dashes(y int) {
	for x := slipEdge; x < SlipWidth-slipEdge; x += 12 {
		c.fillSolid(x, y, x+6, y+2, faint)
	}
}

// newSheet is an empty picture with round corners, which let the page through.
func newSheet(wide, high int, r float64, col color.NRGBA) canvas {
	c := canvas{image.NewNRGBA(image.Rect(0, 0, wide, high))}
	c.fillSolid(0, 0, wide, high, color.NRGBA{col.R, col.G, col.B, 255})
	ir := min(int(math.Ceil(r))+1, min(wide, high)/2)
	fw, fh := float64(wide), float64(high)
	corner := func(x0, y0, x1, y1 int) {
		for y := y0; y < y1; y++ {
			fy := float64(y) + 0.5
			row := y * c.Stride
			for x := x0; x < x1; x++ {
				cover := steps(0.5 - rounded(float64(x)+0.5, fy, 0, 0, fw, fh, r))
				c.Pix[row+x*4+3] = uint8(math.Round(cover * 255))
			}
		}
	}
	corner(0, 0, ir, ir)
	corner(wide-ir, 0, wide, ir)
	corner(0, high-ir, ir, high)
	corner(wide-ir, high-ir, wide, high)
	return c
}
