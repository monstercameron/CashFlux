// SPDX-License-Identifier: MIT

//go:build js && wasm

package stopgap

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math/rand/v2"
	"syscall/js"
	"testing"
)

// needsBrowser skips a test that runs under Node, which draws no pictures.
// tools/webpreview/wasmtest.mjs runs it in a browser.
func needsBrowser(t *testing.T) {
	if js.Global().Get("createImageBitmap").Type() != js.TypeFunction {
		t.Skip("needs a browser")
	}
}

var red, blue = color.RGBA{R: 255, A: 255}, color.RGBA{B: 255, A: 255}

// halves is a picture with a red left half and a blue right half.
func halves(width, height int) image.Image {
	out := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			if x < width/2 {
				out.Set(x, y, red)
			} else {
				out.Set(x, y, blue)
			}
		}
	}
	return out
}

func asJPEG(t *testing.T, picture image.Image) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := jpeg.Encode(&out, picture, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// onItsSide says in the EXIF data of a JPEG that it has to be turned right by a quarter, as a phone does.
func onItsSide(data []byte) []byte {
	about := []byte("Exif\x00\x00MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00\x06\x00\x00\x00\x00\x00\x00")
	segment := append(binary.BigEndian.AppendUint16([]byte{0xff, 0xe1}, uint16(len(about)+2)), about...)
	return append(append(append([]byte{}, data[:2]...), segment...), data[2:]...)
}

func made(t *testing.T, data []byte, longest int) ([]byte, image.Image) {
	t.Helper()
	out, err := SmallerPicture(t.Context(), data, longest)
	if err != nil {
		t.Fatal(err)
	}
	picture, err := jpeg.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	return out, picture
}

// measuring reports that a picture has these measures. A browser may round up where we round down.
func measuring(picture image.Image, width, height int) bool {
	size := picture.Bounds().Size()
	return max(size.X-width, width-size.X, size.Y-height, height-size.Y) <= 1
}

// near reports that a color is about the other one. A JPEG never keeps one exactly.
func near(a, b color.Color) bool {
	close := func(x, y uint32) bool { return max(x, y)-min(x, y) < 0x3000 }
	ar, ag, ab, _ := a.RGBA()
	br, bg, bb, _ := b.RGBA()
	return close(ar, br) && close(ag, bg) && close(ab, bb)
}

func TestAPictureIsMadeSmallerAndUpright(t *testing.T) {
	needsBrowser(t)
	for name, tc := range map[string]struct{ width, height, wantWidth, wantHeight int }{
		"small":            {40, 20, 40, 20},
		"large":            {300, 200, 128, 85},
		"large, on end":    {200, 300, 85, 128},
		"long and low":     {400, 40, 128, 13},
		"only just larger": {130, 129, 128, 127},
	} {
		plain := asJPEG(t, halves(tc.width, tc.height))
		_, picture := made(t, plain, 128)
		if size := picture.Bounds().Size(); !measuring(picture, tc.wantWidth, tc.wantHeight) {
			t.Errorf("%s: %v, want %d by %d", name, size, tc.wantWidth, tc.wantHeight)
		} else if !near(picture.At(size.X/8, size.Y/2), red) || !near(picture.At(size.X*7/8, size.Y/2), blue) {
			t.Errorf("%s: other colors than before", name)
		}

		out, turned := made(t, onItsSide(plain), 128)
		if size := turned.Bounds().Size(); !measuring(turned, tc.wantHeight, tc.wantWidth) {
			t.Errorf("%s, on its side: %v, want %d by %d", name, size, tc.wantHeight, tc.wantWidth)
		} else if !near(turned.At(size.X/2, size.Y/8), red) || !near(turned.At(size.X/2, size.Y*7/8), blue) {
			t.Errorf("%s: it was not turned upright", name)
		}
		if bytes.Contains(out, []byte("Exif")) {
			t.Errorf("%s: the picture still says how and where it was taken", name)
		}
	}
}

func TestWhiteStandsBehindAPicture(t *testing.T) {
	needsBrowser(t)
	var clear bytes.Buffer
	if err := png.Encode(&clear, image.NewNRGBA(image.Rect(0, 0, 40, 40))); err != nil {
		t.Fatal(err)
	}
	if _, picture := made(t, clear.Bytes(), 128); !near(picture.At(20, 20), color.White) {
		t.Errorf("behind it is %v", picture.At(20, 20))
	}
}

func TestABusyPictureIsPressedHarder(t *testing.T) {
	needsBrowser(t)
	noise := image.NewRGBA(image.Rect(0, 0, 1280, 1280))
	dice := rand.New(rand.NewPCG(1, 2))
	for i := range noise.Pix {
		noise.Pix[i] = byte(dice.Uint32())
		if i%4 == 3 {
			noise.Pix[i] = 255
		}
	}
	once := asJPEG(t, noise)
	if out, _ := made(t, once, 1280); len(once) <= enoughBytes || len(out) > len(once)*9/10 {
		t.Errorf("%d bytes became %d", len(once), len(out))
	}
}

func TestABrokenPictureIsRefused(t *testing.T) {
	needsBrowser(t)
	whole := asJPEG(t, halves(200, 200))
	for name, data := range map[string][]byte{"only the beginning": whole[:40], "nonsense": []byte("\x89PNG\r\n\x1a\nand then nothing that makes sense")} {
		if out, err := SmallerPicture(t.Context(), data, 128); !errors.Is(err, ErrPicture) {
			t.Errorf("%s: %d bytes and %v", name, len(out), err)
		}
	}
}

func TestNobodyWaitsForAPictureAfterTheEnd(t *testing.T) {
	needsBrowser(t)
	ctx, cancel := context.WithCancel(t.Context())
	js.Global().Call("queueMicrotask", js.FuncOf(func(js.Value, []js.Value) any { cancel(); return nil }))
	if out, err := SmallerPicture(ctx, asJPEG(t, halves(300, 300)), 128); !errors.Is(err, context.Canceled) || out != nil {
		t.Errorf("%d bytes and %v", len(out), err)
	}
	// The browser still answers, and the next picture is not disturbed by it.
	made(t, asJPEG(t, halves(300, 300)), 128)
}
