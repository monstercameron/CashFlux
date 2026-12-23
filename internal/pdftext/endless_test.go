// SPDX-License-Identifier: MIT

package pdftext_test

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/pdftext"
)

// inTime fails when reading does not end, instead of holding up all tests.
func inTime(t *testing.T, name, stream string) string {
	t.Helper()
	done := make(chan string, 1)
	go func() {
		text, _ := pdftext.ExtractText(buildPDFStr([]string{stream}, true))
		done <- text
	}()
	select {
	case text := <-done:
		return text
	case <-time.After(20 * time.Second):
		t.Fatalf("%s: reading does not end", name)
		return ""
	}
}

// A text block names its font before it shows anything, so nearly every PDF has such a name.
func TestABlockWithAFontIsRead(t *testing.T) {
	for stream, want := range map[string]string{
		"BT /F1 12 Tf 72 700 Td (Rent) Tj ET":              "Rent",
		"BT /F1 12 Tf [(Ca) 20 (fe) -300 (Roma)] TJ ET":    "Cafe Roma",
		"BT /Span <</ActualText (x)>> BDC (Bus) Tj EMC ET": "Bus",
		"BT /F1(Tea)Tj ET":                                 "Tea",
	} {
		if got := inTime(t, stream, stream); got != want {
			t.Errorf("%s: got %q, want %q", stream, got, want)
		}
	}
}

func TestReadingEndsWhereverADelimiterStands(t *testing.T) {
	for _, c := range "()<>[]{}/%\\'\"" {
		for _, stream := range []string{"BT %s ET", "BT %s(Tea) Tj ET", "BT (Tea) Tj%s ET", "BT [%s] TJ ET", "BT %s%s%s ET"} {
			inTime(t, string(c), strings.ReplaceAll(stream, "%s", string(c)))
		}
	}
}

// What opens and is never closed must not be looked for from every place again: a small packed stream
// can hold millions of them.
func TestReadingTakesNoLongerThanTheFileIsLong(t *testing.T) {
	for _, part := range []string{"(", "<4", "[", "[<", "/", ">", "<<"} {
		inTime(t, part, "BT "+strings.Repeat(part, 4<<20/len(part))+" ET")
	}
}
