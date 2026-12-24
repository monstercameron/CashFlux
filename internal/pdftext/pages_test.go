// SPDX-License-Identifier: MIT

package pdftext

import (
	"bytes"
	"compress/zlib"
	"testing"
)

func TestPages(t *testing.T) {
	const page = "<</Type /Page /Parent 1 0 R>>\n"
	var packed bytes.Buffer
	w := zlib.NewWriter(&packed)
	if _, err := w.Write([]byte("<</Type/Page/Parent 1 0 R>><</Type/Page>><</Type/Pages/Kids[2 0 R 3 0 R]>>")); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		file string
		want int
	}{
		"two":                     {"%PDF-1.4\n" + page + page + "<</Type /Pages /Kids [2 0 R 3 0 R]>>", 2},
		"a list that says more":   {"%PDF-1.4\n" + page + "<</Type /Pages /Count 7>>", 7},
		"over two lines":          {"%PDF-1.4\n<</Type\r\n/Page\r\n>>", 1},
		"packed together":         {"%PDF-1.5\n<</Type /ObjStm /Filter /FlateDecode>>\nstream\n" + packed.String() + "\nendstream", 2},
		"together, not packed":    {"%PDF-1.5\n" + page + "<</Type /ObjStm>>\nstream\n<</Type/Page/Parent 1 0 R>>\nendstream\n" + page, 3},
		"a stream without an end": {"%PDF-1.4\n<</Length 9>>\nstream\nBT ET\n" + page, 1},
		"none":                    {"%PDF-1.4\n<</Type /PageLabel>>", 0},
		"encrypted":               {"%PDF-1.4\n" + page + "<</Encrypt 4 0 R>>", 0},
		"another file":            {page, 0},
		"a number without an end": {"%PDF-1.4\n/Count 99999999999999999999", 0},
	} {
		if got := Pages([]byte(c.file)); got != c.want {
			t.Errorf("%s: got %d, want %d", name, got, c.want)
		}
	}
}
