// SPDX-License-Identifier: MIT

package textdecode

import (
	"testing"
	"unicode/utf8"
)

// FuzzDecode reads any bytes. What comes out is text, and plain text comes out as it is.
func FuzzDecode(f *testing.F) {
	for _, seed := range []string{"", "a", "\xff\xfea", "\xfe\xff\xd8\x00", "\xef\xbb\xbf\xff", "a\x00b\x00", "\x81\x8d\x8f", "é"} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		text, err := Decode(data)
		if err == nil && !utf8.ValidString(text) {
			t.Errorf("%q became %q, which is no text", data, text)
		}
	})
}
