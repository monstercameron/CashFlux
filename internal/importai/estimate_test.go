// SPDX-License-Identifier: MIT

package importai

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"
	"math"
	"strings"
	"testing"
)

func pictureOf(t *testing.T, width, height int, jpg bool) []byte {
	t.Helper()
	var out bytes.Buffer
	err := png.Encode(&out, image.NewGray(image.Rect(0, 0, width, height)))
	if jpg {
		out.Reset()
		err = jpeg.Encode(&out, image.NewGray(image.Rect(0, 0, width, height)), nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestSizeOf(t *testing.T) {
	page := "1 0 obj <</Type /Page /Parent 9 0 R>> endobj\n"
	for name, c := range map[string]struct {
		model, mime string
		file        []byte
		text        int
		want        Size
	}{
		"texts":                        {"gpt-6.2-sol", "", nil, 3000, Size{1001, 4000, 4000, 16_000}},
		"pasted plain text":            {"gpt-6.2-sol", "text/plain", bytes.Repeat([]byte("a"), 174), 25, Size{199/3 + 1, 4000, 1199, 16_000}},
		"csv file":                     {"gpt-6.2-sol", "text/csv", bytes.Repeat([]byte("x"), 124), 25, Size{149/3 + 1, 4000, 1149, 16_000}},
		"csv with charset":             {"gpt-6.2-sol", "TEXT/CSV; charset=utf-8", bytes.Repeat([]byte("x"), 124), 25, Size{149/3 + 1, 4000, 1149, 16_000}},
		"empty plain text":             {"gpt-6.2-sol", "text/plain", nil, 0, Size{1, 4000, 1000, 16_000}},
		"a picture":                    {"gpt-6.2-sol", "image/png", pictureOf(t, 1024, 1024, false), 3000, Size{1001 + 1228, 4000, 4000 + 1761, 16_000}},
		"a little more than a square":  {"gpt-6.2-sol", "image/jpeg", pictureOf(t, 33, 1, true), 0, Size{1 + 2, 4000, 1000 + 3, 16_000}},
		"a photo":                      {"gpt-6.2-sol", "image/png", pictureOf(t, 4000, 3000, false), 0, Size{1 + 14_100, 4000, 1000 + 20_210, 16_000}},
		"a photo for a smaller model":  {"gpt-5.4-mini", "image/png", pictureOf(t, 4000, 3000, false), 0, Size{1 + 3000, 4000, 1000 + 20_210, 16_000}},
		"a picture that nobody knows":  {"gpt-6.2-sol", "image/webp", []byte("RIFF"), 0, Size{1 + 36_000, 4000, 1000 + 51_600, 16_000}},
		"a picture that is too large":  {"gpt-6.2-sol", "image/png", pictureOf(t, 32*30_001, 1, false), 0, Size{1 + 36_000, 4000, 1000 + 51_600, 16_000}},
		"two pages":                    {"gpt-6.2-sol", "application/pdf", []byte("%PDF-1.4\n" + page + page), 0, Size{0, 4000, 1000 + 52_000, 64_000}},
		"pages that cannot be counted": {"gpt-6.2-sol", "application/pdf", []byte("%PDF-1.4\n"), 0, Size{0, 4000, 1_050_000, 64_000}},
		"more pages than are sent":     {"gpt-6.2-sol", "application/pdf", []byte("%PDF-1.4\n" + strings.Repeat(page, 200)), 0, Size{0, 4000, 1_050_000, 64_000}},
	} {
		if got := SizeOf(c.model, c.mime, c.file, c.text); got != c.want {
			t.Errorf("%s: got %+v, want %+v", name, got, c.want)
		}
	}
}

func TestCost(t *testing.T) {
	for _, c := range []struct{ in, out, want int64 }{
		{0, 0, 0}, {1000, 100, 2000*1000 + 7001*100}, {272_000, 1, 2000*272_000 + 7001},
		{272_001, 1, 4000*272_001 + 7001 + 3501}, // a long one
	} {
		if got, err := Cost(2000, 7001, c.in, c.out); err != nil || got != c.want {
			t.Errorf("%d and %d: got %d, %v, want %d", c.in, c.out, got, err, c.want)
		}
	}
	for _, price := range []int64{math.MaxInt64, math.MaxInt64 / 2} {
		if _, err := Cost(price, price, longTokens+1, 1); err == nil {
			t.Error("a price that is too large")
		}
		if _, err := Cost(1, math.MaxInt64, longTokens+1, 1); err == nil {
			t.Error("a price for the answer that is too large")
		}
	}
}
