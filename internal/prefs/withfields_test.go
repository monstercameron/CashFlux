// SPDX-License-Identifier: MIT

package prefs

import "testing"

func TestWithFields(t *testing.T) {
	cases := []struct {
		name, raw string
		changes   map[string]any
		want      string
	}{
		{"nothing stored yet", " ", map[string]any{"a": 1}, `{"a":1}`},
		{"the rest stays, also what is unknown", `{"a":1,"from-the-future":{"x":[1.10]}}`, map[string]any{"a": true}, `{"a":true,"from-the-future":{"x":[1.10]}}`},
		{"no change", `{"a":1}`, nil, `{"a":1}`},
	}
	for _, c := range cases {
		if got, err := WithFields(c.raw, c.changes); err != nil || got != c.want {
			t.Errorf("%s: got %s, %v", c.name, got, err)
		}
	}
	if _, err := WithFields("{", nil); err == nil {
		t.Error("damaged preferences would have been replaced")
	}
	if _, err := WithFields("{}", map[string]any{"a": func() {}}); err == nil {
		t.Error("a value that cannot be stored was accepted")
	}
}
