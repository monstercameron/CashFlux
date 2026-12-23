// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// A label counts twice as many characters with letters twice as large, and reads the same.
func TestLabelsTakeTheRoomOfLargeLetters(t *testing.T) {
	for _, c := range []struct {
		larger float64
		count  int
	}{{0.8, 3}, {1, 3}, {1.25, 4}, {2, 6}} {
		got := roomFor("Jan", c.larger)
		if utf8.RuneCountInString(got) != c.count || strings.Trim(got, "\u2060") != "Jan" {
			t.Errorf("letters %.2f times as large: %q", c.larger, got)
		}
	}
}
