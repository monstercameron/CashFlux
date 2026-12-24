// SPDX-License-Identifier: MIT

package samplepicture

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const teal = 0x10b981

var chart = image.Pt(Width, Height)

func points(heights ...float64) []Point {
	var out []Point
	for i, h := range heights {
		out = append(out, Point{Label: "Jan 2" + string(rune('0'+i%10)), Caption: "$14.1k", Height: h})
	}
	return out
}

// opened reads a picture as a browser would, and writes it to the folder in SAMPLE_PICTURES, for a
// person who wants to look at it.
func opened(t *testing.T, name string, file []byte, size image.Point) image.Image {
	t.Helper()
	if dir := os.Getenv("SAMPLE_PICTURES"); dir != "" {
		if err := os.WriteFile(filepath.Join(dir, name+".png"), file, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got := http.DetectContentType(file); got != "image/png" {
		t.Fatalf("%s is %s", name, got)
	}
	if len(file) >= 40_000 {
		t.Errorf("%s takes %d bytes, more than 40 KB", name, len(file))
	}
	picture, err := png.Decode(bytes.NewReader(file))
	if err != nil {
		t.Fatal(name, err)
	}
	if picture.Bounds().Size() != size {
		t.Errorf("%s is %v", name, picture.Bounds())
	}
	return picture
}

func is(picture image.Image, x, y int, want uint32) bool {
	return color.NRGBAModel.Convert(picture.At(x, y)) == rgb(want)
}

// inColumn counts the pixels of a colour in a column.
func inColumn(picture image.Image, x int, want uint32) int {
	n := 0
	for y := range Height {
		if is(picture, x, y, want) {
			n++
		}
	}
	return n
}

func TestBarsStandOnZero(t *testing.T) {
	picture := opened(t, "bars", Bars("Shop revenue by month", teal, points(100, 50, 0, -20)), chart)
	slot := (Width - 2*int(edge)) / 4
	var high [4]int
	for i := range high {
		high[i] = inColumn(picture, int(edge)+slot*i+slot/2, teal)
	}
	if want := int(bottom - top); high[0] < want-1 || high[0] > want {
		t.Errorf("the highest bar is %d pixels high, want about %d", high[0], want)
	}
	if d := high[0] - 2*high[1]; d < -2 || d > 2 {
		t.Errorf("half as much is %d pixels high next to %d", high[1], high[0])
	}
	if high[2] != 0 || high[3] != 0 {
		t.Errorf("nothing and less than nothing have bars of %d and %d pixels", high[2], high[3])
	}
}

func TestLineShowsSmallChanges(t *testing.T) {
	picture := opened(t, "line", Line("Avg order value", teal, points(22.4, 22.6, 22.5)), chart)
	first := func(x int) int {
		for y := 60; y < Height; y++ {
			if is(picture, x, y, teal) {
				return y
			}
		}
		return Height
	}
	left, middle, right := first(int(edge+dot)), first(Width/2), first(Width-int(edge+dot))
	if !(middle < right && right < left) || left-middle < 100 {
		t.Errorf("the dots are at %d, %d and %d", left, middle, right)
	}
}

func TestPicturesOfLittle(t *testing.T) {
	for name, file := range map[string][]byte{
		"bars-none": Bars("Nothing yet", teal, nil), "bars-zero": Bars("Nothing yet", teal, points(0, 0)),
		"line-none": Line("Nothing yet", teal, nil), "line-one": Line("One", teal, points(5)), "line-flat": Line("Flat", teal, points(5, 5, 5)),
	} {
		opened(t, name, file, chart)
	}
}

// The card is dark and not see-through, so that the picture reads the same on a light page. Only its
// round corners let the page through.
func TestTheCardIsItsOwnBackground(t *testing.T) {
	picture := opened(t, "card", Line("Card", teal, points(1, 2)), chart)
	if _, _, _, a := picture.At(0, 0).RGBA(); a != 0 {
		t.Error("the corner is not clear")
	}
	for x := 20; x < Width-20; x++ {
		if _, _, _, a := picture.At(x, 0).RGBA(); a != 0xffff {
			t.Fatalf("the card is see-through at %d", x)
		}
	}
}

func TestTextsNeverTouch(t *testing.T) {
	many := points(550, 4830, 80, 350, 220, 790, 14090, 6070, 6730, 8190)
	picture := opened(t, "many", Line("Brokerage value — five years", 0xa78bfa, many), chart)
	// The labels stand in one row: count the gaps between them that are as wide as they must be.
	gap, words := 0, 0
	for x := range Width {
		empty := true
		for y := labels - 17; y <= labels; y++ {
			empty = empty && is(picture, x, y, 0x1a1a1d)
		}
		if empty {
			gap++
			continue
		}
		if gap >= apart {
			words++
		}
		gap = 0
	}
	if words != 5 {
		t.Errorf("%d labels under ten points, want every second one", words)
	}
}

// The value before a steep rise has its caption below the line, which would run through it above.
func TestTheLineCrossesNoCaption(t *testing.T) {
	picture := opened(t, "steep", Line("Steep", 0xa78bfa, points(5, 6, 100, 60, 20, 90)), chart)
	step := (Width - 2*(edge+dot)) / 5
	x, y := int(edge+dot+step), 0
	for ; !is(picture, x, y, 0xa78bfa); y++ {
	}
	ink := func(from, to int) (n int) {
		for y := from; y < to; y++ {
			for i := x - 34; i < x+34; i++ {
				if is(picture, i, y, 0xe2e8f0) {
					n++
				}
			}
		}
		return n
	}
	if above, below := ink(y-40, y), ink(y+int(2*dot), y+50); above != 0 || below == 0 {
		t.Errorf("%d pixels of a caption above the dot and %d below it", above, below)
	}
	line := []point{{0, 100}, {100, 0}}
	for box, want := range map[image.Rectangle]bool{
		image.Rect(40, 40, 60, 60): true, image.Rect(0, 0, 40, 40): false, image.Rect(60, 60, 99, 99): false, image.Rect(200, 0, 300, 100): false,
	} {
		if crossed(line, box) != want {
			t.Errorf("crossed(%v) is %v", box, !want)
		}
	}
}

func TestALargePaletteIsKept(t *testing.T) {
	c := newCanvas("")
	for i := range 300 {
		c.SetNRGBA(i, 100, color.NRGBA{uint8(i), uint8(i / 256), 7, 255})
	}
	if picture := opened(t, "colours", c.file(), chart); color.NRGBAModel.Convert(picture.At(299, 100)) != (color.NRGBA{43, 1, 7, 255}) {
		t.Error("a colour is lost")
	}
}

func TestEveryLetterIsThere(t *testing.T) {
	from := letters()
	for _, s := range []style{small, large} {
		for i, wide := range s.wides {
			ink := 0
			for y := range cellHigh {
				for x := range cellWide {
					if from.GrayAt(i%16*cellWide+x, (s.row+i/16)*cellHigh+y).Y > 0 {
						ink++
					}
				}
			}
			if wide <= 0 || (ink == 0) != (i == 0) {
				t.Errorf("letter %d of row %d: %d wide, %d pixels", i, s.row, wide, ink)
			}
		}
	}
	if small.width("né") != small.width("n?") || small.width(strings.Repeat("a", 3)) != 3*small.width("a") {
		t.Error("the width of a text is wrong")
	}
}
