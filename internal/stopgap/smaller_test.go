// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package stopgap

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"testing"
)

func TestSmallerPictureTakesOnlyPictures(t *testing.T) {
	for name, tc := range map[string]struct {
		data string
		want error
	}{
		"JPEG":       {"\xff\xd8\xff\xe0", nil},
		"PNG":        {"\x89PNG\r\n\x1a\n", nil},
		"GIF":        {"GIF89a", nil},
		"WebP":       {"RIFF\x00\x00\x00\x00WEBPVP8 ", nil},
		"HEIC":       {"\x00\x00\x00\x18ftypheic", nil},
		"AVIF":       {"\x00\x00\x00\x18ftypavif", nil},
		"a film":     {"\x00\x00\x00\x18ftypisom", ErrPicture},
		"sound":      {"RIFF\x00\x00\x00\x00WAVEfmt ", ErrPicture},
		"SVG":        {"<svg xmlns='http://www.w3.org/2000/svg'/>", ErrPicture},
		"nothing":    {"", ErrPicture},
		"too large":  {"\xff\xd8\xff" + string(make([]byte, MaxPicture)), ErrPictureTooLarge},
		"just right": {"\xff\xd8\xff" + string(make([]byte, MaxPicture-3)), nil},
	} {
		out, err := SmallerPicture(t.Context(), []byte(tc.data), 1280)
		if !errors.Is(err, tc.want) || err == nil && string(out) != tc.data {
			t.Errorf("%s: %d bytes and %v, want %v", name, len(out), err, tc.want)
		}
	}
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := SmallerPicture(gone, []byte("GIF89a"), 1280); !errors.Is(err, context.Canceled) {
		t.Errorf("after the end it said %v", err)
	}
}

func TestMeasures(t *testing.T) {
	picture := image.NewGray(image.Rect(0, 0, 300, 20))
	var asJPEG, asPNG bytes.Buffer
	if err := errors.Join(jpeg.Encode(&asJPEG, picture, nil), png.Encode(&asPNG, picture)); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"JPEG": asJPEG.Bytes(), "PNG": asPNG.Bytes()} {
		if width, height := measures(data); width != 300 || height != 20 {
			t.Errorf("%s is %d by %d", name, width, height)
		}
		for cut := range min(len(data), 200) { // a broken file never stops the app
			measures(data[:cut])
		}
	}
	if width, height := measures([]byte("GIF89a, whatever")); width != 0 || height != 0 {
		t.Errorf("the measures of a GIF were made up: %d by %d", width, height)
	}
}

func TestFitted(t *testing.T) {
	for _, tc := range [][4]int{{4032, 3024, 1280, 960}, {3024, 4032, 960, 1280}, {640, 480, 640, 480}, {1280, 1280, 1280, 1280}, {9000, 2, 1280, 1}} {
		if width, height := fitted(tc[0], tc[1], 1280); width != tc[2] || height != tc[3] {
			t.Errorf("%d by %d became %d by %d, want %d by %d", tc[0], tc[1], width, height, tc[2], tc[3])
		}
	}
}
