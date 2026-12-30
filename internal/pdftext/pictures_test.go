// SPDX-License-Identifier: MIT

package pdftext

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"testing"
)

func objectOf(n int, content string) string { return fmt.Sprintf("%d 0 obj\n%s\nendobj\n", n, content) }

func streamOf(content string) string {
	return fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content)
}

func packedOf(t *testing.T, content string) string {
	t.Helper()
	var out bytes.Buffer
	w := zlib.NewWriter(&out)
	if _, err := w.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("<< /Type /ObjStm /Filter /FlateDecode /Length %d >>\nstream\n%s\nendstream", out.Len(), out.String())
}

func TestPictures(t *testing.T) {
	const words, scan, logo = "BT (06/15 RENT -900.00) Tj ET", "q 612 0 0 792 0 0 cm /Im0 Do Q", "q 50 0 0 50 0 700 cm /Logo Do Q"
	for name, c := range map[string]struct {
		file string
		want int
	}{
		"text": {objectOf(1, "<< /Type /Page /Contents 2 0 R >>") + objectOf(2, streamOf(words)), 0},
		"one of two is scanned": {
			objectOf(1, "<< /Type /Page /Contents 2 0 R >>") + objectOf(2, streamOf(words)) + objectOf(3, "<< /Type /Page /Contents 4 0 R >>") + objectOf(4, streamOf(scan)), 1,
		},
		"a logo above the text":    {objectOf(1, "<< /Type /Page /Contents [2 0 R 3 0 R] >>") + objectOf(2, streamOf(logo)) + objectOf(3, streamOf(words)), 0},
		"a blank page":             {objectOf(1, "<< /Type /Page /Contents 2 0 R >>") + objectOf(2, streamOf("q Q")) + objectOf(3, "<< /Type /Page >>"), 0},
		"its content is not there": {objectOf(1, "<< /Type /Page /Contents 9 0 R >>") + objectOf(2, streamOf(scan)), 0},
		"pages that are packed": {
			objectOf(1, packedOf(t, "5 0 6 90 << /Type /Page /Resources << /XObject << /Im0 7 0 R >> >> /Contents 2 0 R >> << /Type /Page /Contents 3 0 R >>")) +
				objectOf(2, streamOf(scan)) + objectOf(3, streamOf(words)), 1,
		},
	} {
		if got := Pictures([]byte("%PDF-1.4\n" + c.file + "%%EOF")); got != c.want {
			t.Errorf("%s: %d pages, want %d", name, got, c.want)
		}
	}
	for _, other := range []string{"", "a text", "%PDF-1.4 /Encrypt"} {
		if Pictures([]byte(other)) != 0 {
			t.Errorf("%q has pages", other)
		}
	}
}
