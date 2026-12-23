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
		larger     float64
		gap, count int
	}{{0.8, 0, 3}, {1, 0, 3}, {1.25, 0, 4}, {2, 0, 6}, {1, axisGap, 3}, {2, axisGap, 8}} {
		got := roomFor("Jan", c.larger, c.gap)
		if utf8.RuneCountInString(got) != c.count || strings.Trim(got, "\u2060") != "Jan" {
			t.Errorf("letters %.2f times as large: %q", c.larger, got)
		}
	}
}
