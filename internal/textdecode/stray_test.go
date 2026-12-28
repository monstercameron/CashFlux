// SPDX-License-Identifier: MIT

package textdecode

import (
	"strings"
	"testing"
)

func TestWithoutNUL(t *testing.T) {
	long := strings.Repeat("a line of text\n", 10)
	for _, c := range []struct {
		text, want string
		ok         bool
	}{
		{"", "", true}, {"abc", "abc", true}, {"abc\x00\x01\x02def", "", false}, {"\x00", "", false},
		{long + "F\x00ood\x00\n", long + "Food\n", true}, {long + strings.Repeat("\x00", 9), "", false},
	} {
		if got, ok := WithoutNUL(c.text); got != c.want || ok != c.ok {
			t.Errorf("%q: %q, %v", c.text, got, ok)
		}
	}
}
