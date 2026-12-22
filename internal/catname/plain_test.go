// SPDX-License-Identifier: MIT

package catname

import "testing"

func TestPlain(t *testing.T) {
	for name, want := range map[string]string{
		"": "", "  Eating  Out ": "eating out", "Café": "cafe", "Cafe\u0301": "cafe", "GROSSE Straße": "grosse strasse", "Łódź": "lodz", "食費": "食費",
	} {
		if got := Plain(name); got != want {
			t.Errorf("Plain(%q) = %q, want %q", name, got, want)
		}
	}
}
