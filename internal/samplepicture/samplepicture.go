// SPDX-License-Identifier: MIT

// Package samplepicture draws the charts and receipts the example household keeps among its files, and
// writes its PDF. The pictures are ordinary PNG files, drawn at twice the size they are shown in, on a
// card of their own, so that they read the same on a light and on a dark page.
package samplepicture

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
)

// Point is one bar or one dot.
type Point struct {
	// Label stands under the point, Caption next to it.
	Label, Caption string
	// Height is how high the point is, in any unit. It is a length in a picture, no amount.
	Height float64
}

// Width and Height are the size of a chart in pixels.
const (
	Width  = 720
	Height = 376
)

const (
	edge     = 28.0 // space left and right
	top      = 96.0 // the highest a point goes
	bottom   = 312.0
	labels   = 346 // the line the labels stand on
	dot      = 7.0
	apart    = 14 // least space between two texts next to each other
	fromLine = 16 // space between a point and its caption
)

var (
	card  = rgb(0x1a1a1d)
	white = rgb(0xe2e8f0)
	grey  = rgb(0x9aa8bc)
	rule  = rgb(0x3a3d44)
)

// Bars draws one bar for each point, all standing on zero. A point below zero has no bar.
func Bars(title string, colour uint32, points []Point) []byte {
	c := newCanvas(title)
	most := 0.0
	for _, p := range points {
		most = max(most, p.Height)
	}
	slot := (Width - 2*edge) / float64(max(len(points), 1))
	wide := min(slot*0.56, 72)
	for i, p := range points {
		mid := edge + slot*(float64(i)+0.5)
		y := bottom
		if most > 0 {
			y = bottom - max(p.Height, 0)/most*(bottom-top)
		}
		c.bar(mid-wide/2, y, mid+wide/2, bottom, 8, rgb(colour))
		c.centred(small, p.Caption, mid, int(y)-fromLine+4, white)
		c.centred(small, p.Label, mid, labels, grey)
	}
	return c.file()
}

// Line draws the points as one line. It runs from the lowest to the highest point and not from zero,
// so that small changes can be seen. Texts that would touch are left out: the labels from the right,
// the captions after the highest, the lowest, the last and the first.
func Line(title string, colour uint32, points []Point) []byte {
	c := newCanvas(title)
	n := len(points)
	if n == 0 {
		return c.file()
	}
	high, low := 0, 0
	for i, p := range points {
		if p.Height > points[high].Height {
			high = i
		}
		if p.Height < points[low].Height {
			low = i
		}
	}
	at := make([]point, n)
	for i, p := range points {
		at[i] = point{Width / 2, (top + bottom) / 2}
		if n > 1 {
			at[i].x = edge + dot + (Width-2*(edge+dot))*float64(i)/float64(n-1)
		}
		if span := points[high].Height - points[low].Height; span > 0 {
			at[i].y = bottom - 44 - (p.Height-points[low].Height)/span*(bottom-44-top)
		}
	}
	c.under(at, rgb(colour))
	for i := range n - 1 {
		c.stroke(at[i], at[i+1], 2.5, rgb(colour))
	}
	for _, p := range at {
		c.disc(p, dot+3, card)
		c.disc(p, dot, rgb(colour))
	}

	var taken []image.Rectangle
	place := func(text string, x float64, y int, col color.NRGBA) bool {
		w := small.width(text)
		left := min(max(int(math.Round(x))-w/2, int(edge)), Width-int(edge)-w)
		box := image.Rect(left-apart/2, y-18, left+w+apart/2, y+6)
		for _, t := range taken {
			if t.Overlaps(box) {
				return false
			}
		}
		if crossed(at, image.Rect(left, y-16, left+w, y)) {
			return false
		}
		taken = append(taken, box)
		c.text(small, text, left, y, col)
		return true
	}
	for i := n - 1; i >= 0; i-- {
		place(points[i].Label, at[i].x, labels, grey)
	}
	order := []int{high, low, n - 1, 0}
	for i := range n {
		order = append(order, i)
	}
	told := make([]bool, n)
	for _, i := range order {
		if told[i] {
			continue
		}
		told[i] = true
		text, x, above, below := points[i].Caption, at[i].x, int(at[i].y)-fromLine, int(at[i].y)+fromLine+16
		if valley(at, i) {
			above, below = below, above
		}
		aside := float64(small.width(text)) / 2
		// A caption that finds no place clear of the line and of the other texts is left out.
		_ = place(text, x, above, white) || place(text, x, below, white) ||
			place(text, x-aside, above, white) || place(text, x+aside, above, white)
	}
	return c.file()
}

// valley says that the line comes down to a point and goes up after it: its caption goes below.
func valley(at []point, i int) bool {
	falls := i > 0 && at[i-1].y < at[i].y
	rises := i < len(at)-1 && at[i+1].y < at[i].y
	return falls && (rises || i == len(at)-1) || rises && i == 0
}

// crossed says that the line runs through a box, or so close to it that a text in it is hard to read.
func crossed(at []point, box image.Rectangle) bool {
	const near = 3
	for i := range max(len(at)-1, 0) {
		a, b := at[i], at[i+1]
		from, to := max(a.x, float64(box.Min.X-near)), min(b.x, float64(box.Max.X+near))
		if from > to {
			continue
		}
		slope := (b.y - a.y) / (b.x - a.x)
		y0, y1 := a.y+slope*(from-a.x), a.y+slope*(to-a.x)
		if max(y0, y1) > float64(box.Min.Y-near) && min(y0, y1) < float64(box.Max.Y+near) {
			return true
		}
	}
	return false
}

type point struct{ x, y float64 }

// canvas is a picture that is being drawn. Everything is drawn by how much of a pixel it covers, in
// sixteen steps, which keeps the edges smooth and the file small.
type canvas struct{ *image.NRGBA }

func newCanvas(title string) canvas {
	c := newSheet(Width, Height, 20, card)
	c.text(large, title, int(edge), 50, white)
	c.fill(int(edge), int(bottom), Width-int(edge), int(bottom)+2, func(_, _ float64) float64 { return 1 }, rule)
	return c
}

// fill colours the pixels of a rectangle by how much of each the shape covers: 0 or less is not at
// all, 1 or more is all of it.
func (c canvas) fill(x0, y0, x1, y1 int, cover func(x, y float64) float64, col color.NRGBA) {
	r := image.Rect(x0, y0, x1, y1).Intersect(c.Rect)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			c.blend(x, y, steps(cover(float64(x)+0.5, float64(y)+0.5)), col)
		}
	}
}

func (c canvas) blend(x, y int, cover float64, col color.NRGBA) {
	if cover == 0 {
		return
	}
	cover *= float64(col.A) / 255
	was := c.NRGBAAt(x, y)
	mix := func(a, b uint8) uint8 { return uint8(math.Round(float64(a) + (float64(b)-float64(a))*cover)) }
	c.SetNRGBA(x, y, color.NRGBA{mix(was.R, col.R), mix(was.G, col.G), mix(was.B, col.B), was.A})
}

// bar is a rectangle that is round at the top.
func (c canvas) bar(x0, y0, x1, y1, r float64, col color.NRGBA) {
	c.fill(int(x0)-1, int(y0)-1, int(x1)+2, int(y1), func(x, y float64) float64 {
		return 0.5 - rounded(x, y, x0, y0, x1, y1+2*r, r)
	}, col)
}

func (c canvas) disc(p point, r float64, col color.NRGBA) {
	c.fill(int(p.x-r)-1, int(p.y-r)-1, int(p.x+r)+2, int(p.y+r)+2, func(x, y float64) float64 {
		return r + 0.5 - math.Hypot(x-p.x, y-p.y)
	}, col)
}

// stroke is a line with round ends, half as wide as it says.
func (c canvas) stroke(a, b point, half float64, col color.NRGBA) {
	dx, dy := b.x-a.x, b.y-a.y
	c.fill(int(a.x-half)-1, int(min(a.y, b.y)-half)-1, int(b.x+half)+2, int(max(a.y, b.y)+half)+2, func(x, y float64) float64 {
		t := min(max(((x-a.x)*dx+(y-a.y)*dy)/(dx*dx+dy*dy), 0), 1)
		return half + 0.5 - math.Hypot(x-a.x-t*dx, y-a.y-t*dy)
	}, col)
}

// under tints the space between the line and the bottom.
func (c canvas) under(at []point, col color.NRGBA) {
	col.A = 36
	for i := range len(at) - 1 {
		a, b := at[i], at[i+1]
		c.fill(int(math.Round(a.x)), int(min(a.y, b.y)), int(math.Round(b.x)), int(bottom), func(x, y float64) float64 {
			if y < a.y+(b.y-a.y)*(x-a.x)/(b.x-a.x) {
				return 0
			}
			return 1
		}, col)
	}
}

func (c canvas) centred(s style, text string, x float64, y int, col color.NRGBA) {
	c.text(s, text, int(math.Round(x))-s.width(text)/2, y, col)
}

// file is the picture as a PNG, with a list of its colours when there are few enough.
func (c canvas) file() []byte {
	var picture image.Image = c.NRGBA
	if few := listed(c.NRGBA); few != nil {
		picture = few
	}
	var b bytes.Buffer
	if err := png.Encode(&b, picture); err != nil { // cannot happen: the size is fixed and a buffer takes everything
		panic("samplepicture: " + err.Error())
	}
	return b.Bytes()
}

func listed(from *image.NRGBA) *image.Paletted {
	to := image.NewPaletted(from.Rect, nil)
	index := map[color.NRGBA]uint8{}
	for y := range from.Rect.Dy() {
		for x := range from.Rect.Dx() {
			col := from.NRGBAAt(x, y)
			i, known := index[col]
			if !known {
				if len(to.Palette) == 256 {
					return nil
				}
				i = uint8(len(to.Palette))
				index[col] = i
				to.Palette = append(to.Palette, col)
			}
			to.Pix[to.PixOffset(x, y)] = i
		}
	}
	return to
}

// rounded is how far a place is outside a rectangle with round corners, below zero inside it.
func rounded(x, y, x0, y0, x1, y1, r float64) float64 {
	dx := math.Abs(x-(x0+x1)/2) - (x1-x0)/2 + r
	dy := math.Abs(y-(y0+y1)/2) - (y1-y0)/2 + r
	return math.Hypot(max(dx, 0), max(dy, 0)) + min(max(dx, dy), 0) - r
}

// steps brings how much is covered to one of sixteen steps from 0 to 1.
func steps(cover float64) float64 {
	return math.Round(min(max(cover, 0), 1)*15) / 15
}

func rgb(c uint32) color.NRGBA { return color.NRGBA{uint8(c >> 16), uint8(c >> 8), uint8(c), 255} }
