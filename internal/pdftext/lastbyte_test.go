// SPDX-License-Identifier: MIT

package pdftext_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/pdftext"
)

// A packed page ends with a checksum, whose last byte can be a line break or a space (#762).
func TestAPageIsReadWhateverItsLastByteIs(t *testing.T) {
	ends := map[byte]bool{}
	// The last byte is a sum of the characters, so one more A each time brings it to every value there is.
	for i := range 256 {
		text := "PAGE" + strings.Repeat("A", i)
		file := buildPDFStr([]string{"BT (" + text + ") Tj ET"}, true)
		ends[file[bytes.LastIndex(file, []byte("\nendstream"))-1]] = true
		if got, err := pdftext.ExtractText(file); got != text {
			t.Fatalf("got %q, %v, want %q", got, err, text)
		}
	}
	if len(ends) != 256 {
		t.Errorf("the pages ended with %d different bytes, want all 256", len(ends))
	}
}
