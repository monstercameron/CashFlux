// SPDX-License-Identifier: MIT

package samplepicture

import (
	"bytes"
	_ "embed"
	"image"
	"image/color"
	"image/png"
	"sync"
)

// letters.png holds the letters the pictures are written with, 16 to a row: the signs of ASCII from
// the space on and then the long dash, first small, then large. They are the letters of Inter
// (copyright 2016 The Inter Project Authors, SIL Open Font License 1.1), the typeface of the app, in
// 22 pixels at weight 500 and in 30 pixels at weight 600.
//
//go:embed letters.png
var lettersFile []byte

var letters = sync.OnceValue(func() *image.Gray {
	picture, err := png.Decode(bytes.NewReader(lettersFile))
	if err != nil {
		panic("samplepicture: letters.png: " + err.Error())
	}
	return picture.(*image.Gray)
})

const (
	cellWide, cellHigh = 36, 40
	inCell, onLine     = 3, 30 // where in its cell a letter begins, and the line it stands on
	dash               = 0x7f - ' '
)

// style is one size of the letters: its first row in letters.png and how wide each letter is.
type style struct {
	row   int
	wides [dash + 1]int
}

var (
	small = style{0, [...]int{
		6, 7, 11, 14, 14, 22, 14, 7, 8, 8, 11, 15, 7, 10, 7, 8,
		14, 9, 14, 14, 14, 13, 14, 13, 14, 14, 7, 7, 15, 15, 15, 12,
		22, 16, 14, 16, 16, 13, 13, 16, 16, 6, 13, 15, 12, 20, 17, 17,
		14, 17, 14, 14, 14, 16, 16, 22, 15, 15, 14, 8, 8, 8, 10, 10,
		7, 12, 14, 13, 14, 13, 8, 14, 13, 6, 6, 12, 6, 20, 13, 13,
		14, 14, 9, 12, 7, 13, 13, 18, 12, 13, 12, 10, 8, 10, 15, 22,
	}}
	large = style{6, [...]int{
		8, 10, 16, 19, 20, 30, 20, 10, 11, 11, 16, 20, 10, 14, 10, 11,
		20, 13, 19, 19, 20, 18, 19, 17, 19, 19, 10, 10, 20, 20, 20, 16,
		30, 22, 20, 22, 22, 18, 18, 22, 22, 8, 17, 21, 17, 28, 23, 23,
		19, 23, 20, 20, 20, 22, 22, 31, 22, 21, 20, 11, 11, 11, 14, 14,
		11, 17, 19, 17, 19, 18, 12, 19, 18, 8, 8, 17, 8, 27, 18, 18,
		19, 19, 12, 16, 11, 18, 18, 25, 17, 18, 17, 14, 11, 14, 20, 30,
	}}
)

// place is where a sign is among the letters. One that is missing there is written as a question mark.
func place(sign rune) int {
	switch {
	case sign == '—':
		return dash
	case sign < ' ' || sign > '~':
		return '?' - ' '
	}
	return int(sign - ' ')
}

func (s style) width(text string) int {
	w := 0
	for _, sign := range text {
		w += s.wides[place(sign)]
	}
	return w
}

// text writes a line that begins at x and stands on y.
func (c canvas) text(s style, text string, x, y int, col color.NRGBA) {
	from := letters()
	for _, sign := range text {
		i := place(sign)
		cx, cy := i%16*cellWide, (s.row+i/16)*cellHigh
		for dy := range cellHigh {
			srcRow := from.Pix[(cy+dy)*from.Stride+cx : (cy+dy)*from.Stride+cx+cellWide]
			py := y - onLine + dy
			for dx, cover := range srcRow {
				if cover > 0 {
					c.blend(x-inCell+dx, py, float64(cover)/255, col)
				}
			}
		}
		x += s.wides[i]
	}
}
