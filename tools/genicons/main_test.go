// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"encoding/binary"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func loadFavicon(t *testing.T) dialSVG {
	t.Helper()
	dial, err := parseDialSVG(filepath.Join("..", "..", "web", "favicon.svg"))
	if err != nil {
		t.Fatalf("parse web/favicon.svg: %v", err)
	}
	return dial
}

func TestGeneratedIconsAreByteIdentical(t *testing.T) {
	dial := loadFavicon(t)
	for _, asset := range icons {
		want, err := renderPNG(dial, asset.size, asset.mode)
		if err != nil {
			t.Fatalf("render %s: %v", asset.name, err)
		}
		got, err := os.ReadFile(filepath.Join("..", "..", "web", asset.name))
		if err != nil {
			t.Fatalf("read %s: %v", asset.name, err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s differs from deterministic generator output", asset.name)
		}
	}
	want, err := renderICO(dial)
	if err != nil {
		t.Fatalf("render favicon.ico: %v", err)
	}
	got, err := os.ReadFile(filepath.Join("..", "..", "web", "favicon.ico"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Error("favicon.ico differs from deterministic generator output")
	}
}

func TestICOContainsValid16_32And48PixelImages(t *testing.T) {
	dial := loadFavicon(t)
	data, err := renderICO(dial)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) < 6 || binary.LittleEndian.Uint16(data[0:2]) != 0 || binary.LittleEndian.Uint16(data[2:4]) != 1 || binary.LittleEndian.Uint16(data[4:6]) != 3 {
		t.Fatalf("ICO directory header is invalid: %x", data[:min(len(data), 6)])
	}
	for i, wantSize := range []int{16, 32, 48} {
		entry := data[6+i*16 : 6+(i+1)*16]
		width, height := int(entry[0]), int(entry[1])
		if width != wantSize || height != wantSize {
			t.Errorf("entry %d size = %dx%d, want %dx%d", i, width, height, wantSize, wantSize)
		}
		length := int(binary.LittleEndian.Uint32(entry[8:12]))
		offset := int(binary.LittleEndian.Uint32(entry[12:16]))
		if offset < 54 || length < 1 || offset+length > len(data) {
			t.Fatalf("entry %d has invalid PNG bounds: offset=%d length=%d", i, offset, length)
		}
		img, err := png.Decode(bytes.NewReader(data[offset : offset+length]))
		if err != nil {
			t.Errorf("entry %d PNG decode: %v", i, err)
		} else if img.Bounds().Dx() != wantSize || img.Bounds().Dy() != wantSize {
			t.Errorf("entry %d PNG dimensions = %v", i, img.Bounds())
		}
	}
}

// TestSVGMatchesOpeningDialWithoutFonts verifies that favicon.svg draws the same dial-with-red-needle
// mark shown in cmd/cashflux-web/index.html, without fonts, fits inside the maskable safe circle,
// and remains legible at 16 px.
func TestSVGMatchesOpeningDialWithoutFonts(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "web", "favicon.svg"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range [][]byte{[]byte(`role="img"`), []byte(`aria-label="CashFlux"`)} {
		if !bytes.Contains(data, want) {
			t.Errorf("favicon.svg missing %q", want)
		}
	}
	if bytes.Contains(data, []byte("<text")) || bytes.Contains(data, []byte("font-family")) {
		t.Error("favicon.svg must draw the dial as shapes without fonts")
	}
	indexHTML, err := os.ReadFile(filepath.Join("..", "..", "cmd", "cashflux-web", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	// Verify the opening page and favicon share the 32x32 dial palette and 38-degree red needle.
	for _, want := range []string{`viewBox="0 0 32 32"`, "--paper: #e6ede4", "--ink: #16261f", "--needle: #b3261e", "rotate: 38deg"} {
		if !strings.Contains(string(indexHTML), want) {
			t.Fatalf("cmd/cashflux-web/index.html missing %q", want)
		}
	}
	dial := loadFavicon(t)
	if dial.viewSize != 32 {
		t.Errorf("favicon.svg viewBox size = %g, want 32", dial.viewSize)
	}
	// Needle angle from 12 o'clock (upwards) matches the 38-degree angle in index.html within 1 degree.
	angleDeg := math.Atan2(dial.needle.x2-dial.needle.x1, dial.needle.y1-dial.needle.y2) * 180 / math.Pi
	if math.Abs(angleDeg-38) > 1.0 {
		t.Errorf("needle angle = %.2f deg, want ~38 deg", angleDeg)
	}
	// Maskable safe circle has radius 40% of icon width (12.8 on a 32x32 viewBox).
	maskOuter := (dial.ring.r + dial.ring.strokeWidth/2) * maskableScale
	safeRadius := dial.viewSize * 0.40
	if maskOuter >= safeRadius {
		t.Errorf("maskable outer radius %.2f exceeds safe circle %.2f", maskOuter, safeRadius)
	}
	// At 16 px, both the ink ring and the red needle must produce clearly visible pixels.
	raw16, err := renderPNG(dial, 16, "rounded")
	if err != nil {
		t.Fatal(err)
	}
	img16, err := png.Decode(bytes.NewReader(raw16))
	if err != nil {
		t.Fatal(err)
	}
	var inkPixels, redPixels int
	for y := range 16 {
		for x := range 16 {
			r, g, b, a := img16.At(x, y).RGBA()
			if a < 0x8000 {
				continue
			}
			r8, g8, b8 := r>>8, g>>8, b>>8
			if r8 > g8+40 && r8 > b8+40 {
				redPixels++
			}
			if r8 < 0x60 && g8 < 0x70 && b8 < 0x65 {
				inkPixels++
			}
		}
	}
	if redPixels < 4 {
		t.Errorf("16 px icon has only %d red needle pixels, want >= 4", redPixels)
	}
	if inkPixels < 20 {
		t.Errorf("16 px icon has only %d ink dial pixels, want >= 20", inkPixels)
	}
}

func TestBadgeIsMonochromeAlphaMask(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "web", "badge-72.png"))
	if err != nil {
		t.Fatalf("read web/badge-72.png: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("decode badge-72.png: %v", err)
	}
	if b := img.Bounds(); b.Dx() != 72 || b.Dy() != 72 {
		t.Fatalf("badge size = %v, want 72x72", b)
	}
	if _, _, _, a := img.At(0, 0).RGBA(); a != 0 {
		t.Errorf("badge corner alpha = %d, want 0 (transparent)", a)
	}
	var opaque int
	for y := range 72 {
		for x := range 72 {
			r, g, b, a := img.At(x, y).RGBA()
			if a == 0 {
				continue
			}
			// Premultiplied white has R == G == B == A.
			if r != a || g != a || b != a {
				t.Fatalf("badge pixel (%d,%d) is not monochrome white: rgba=(%d,%d,%d,%d)", x, y, r, g, b, a)
			}
			if a == 0xFFFF {
				opaque++
			}
		}
	}
	if opaque < 300 {
		t.Errorf("badge has only %d opaque white pixels, want >= 300", opaque)
	}
}
