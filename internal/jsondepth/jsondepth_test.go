// SPDX-License-Identifier: MIT

package jsondepth

import (
	"encoding/json"
	"strings"
	"testing"
)

func nested(levels int) string {
	return strings.Repeat(`{"a":[`, levels/2) + strings.Repeat(`]}`, levels/2)
}

func TestExceeds(t *testing.T) {
	for name, c := range map[string]struct {
		text string
		want bool
	}{
		"nothing":            {"", false},
		"as deep as allowed": {nested(most), false},
		"deeper":             {nested(most + 2), true},
		"only brackets":      {strings.Repeat("[", 20_000), true},
		"brackets in a text": {`["` + strings.Repeat("[", 20_000) + `"]`, false},
		"after a quote":      {`["\"` + strings.Repeat("[", 20_000) + `"]`, false},
		"after a backslash":  {`["\\",` + strings.Repeat("[", 20_000), true},
		"many side by side":  {"[" + strings.Repeat("[],", 20_000) + "[]]", false},
		"a letter":           {"Dear bank [please] help", false},
	} {
		if got := Exceeds(c.text); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
		if got := Exceeds([]byte(c.text)); got != c.want {
			t.Errorf("%s as bytes: %v", name, got)
		}
	}
}

// levels is how deep a JSON text is nested.
func levels(text string) int {
	deepest, depth := 0, 0
	for read := json.NewDecoder(strings.NewReader(text)); ; {
		token, err := read.Token()
		if err != nil {
			return deepest
		}
		switch token {
		case json.Delim('['), json.Delim('{'):
			depth++
			deepest = max(deepest, depth)
		case json.Delim(']'), json.Delim('}'):
			depth--
		}
	}
}

// Whatever passes is not deeper than allowed, and no JSON that is not deeper is refused.
func FuzzExceeds(f *testing.F) {
	for _, seed := range []string{nested(most), nested(most + 2), `{"a":"\\\"["}`, `[]]`, `"`} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, text string) {
		if json.Valid([]byte(text)) && levels(text) > most != Exceeds(text) {
			t.Errorf("%q has %d levels", text, levels(text))
		}
	})
}
