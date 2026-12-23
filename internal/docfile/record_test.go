// SPDX-License-Identifier: MIT

package docfile_test

import (
	"bytes"
	"errors"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/artifacts"
	"github.com/monstercameron/CashFlux/internal/docfile"
)

func TestRecord(t *testing.T) {
	for _, c := range []struct{ file, mime, data, name, kind, noted string }{
		{" Receipt.PNG ", "image/png", string(pngTestBytes), "Receipt", artifacts.KindImage, "image/png"},
		{"lease.pdf", "", "%PDF-1.7", "lease", artifacts.KindPDF, "application/pdf"},
		{"bank.csv", "", "a,b\n1,2\n", "bank", artifacts.KindCSV, ""},
		{"bank", "text/csv", "a,b\n1,2\n", "bank", artifacts.KindCSV, "text/csv"},
		{"notes 1.2 (final)", "text/plain", "x", "notes 1.2 (final)", artifacts.KindDocument, "text/plain"},
		{".csv", "text/plain", "", "", "", ""},
	} {
		got, err := docfile.Record(c.file, c.mime, []byte(c.data))
		if c.data == "" {
			if !errors.Is(err, docfile.ErrEmpty) || got.Digest != "" {
				t.Errorf("%s: got %+v, %v", c.file, got, err)
			}
			continue
		}
		if err != nil || got.Name != c.name || got.Kind != c.kind || got.MIME != c.noted || got.Size != len(c.data) || len(got.Digest) != 64 || got.ID != "" {
			t.Errorf("%s: got %+v, %v", c.file, got, err)
		}
		if isTable := c.kind == artifacts.KindCSV; isTable && (!slices.Equal(got.Columns, []string{"a", "b"}) || len(got.Rows) != 1) || !isTable && got.Columns != nil {
			t.Errorf("%s: the table is %v %v", c.file, got.Columns, got.Rows)
		}
	}
	if _, err := docfile.Record("a.html", "text/html", []byte("<p>")); !errors.Is(err, docfile.ErrUnsupported) {
		t.Errorf("got %v", err)
	}
	above := bytes.Repeat([]byte("%PDF-"), 4_100_000)
	if _, err := docfile.Record("old.pdf", "application/pdf", above); !errors.Is(err, docfile.ErrTooLarge) {
		t.Errorf("Record above 20 MB: got %v", err)
	}
	if got, err := docfile.RecordAgain("old.pdf", "application/pdf", above); err != nil || got.Size != len(above) || got.Kind != artifacts.KindPDF {
		t.Errorf("RecordAgain above 20 MB: got %+v, %v", got, err)
	}
}

func TestEnding(t *testing.T) {
	for name, want := range map[string]string{"a.PDF": ".pdf", " a.b.csv ": ".csv", "a": "", "a.": "", "a.b c": "", "v1.2 (new)": "", "a.verylong": ""} {
		if got := docfile.Ending(name); got != want {
			t.Errorf("%q: got %q", name, got)
		}
	}
}
