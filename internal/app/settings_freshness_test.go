// SPDX-License-Identifier: MIT

package app

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

func TestParseFreshnessDays(t *testing.T) {
	cases := []struct {
		raw    string
		want   int
		wantOK bool
	}{
		{"", 0, false},
		{"   ", 0, false},
		{"abc", 0, false},
		{"1.5", 0, false},
		{"-1", 0, false},
		{"-30", 0, false},
		{"0", settings.AgeNever, true},
		{" 0 ", settings.AgeNever, true},
		{"1", 1, true},
		{"30", 30, true},
		{" 14 ", 14, true},
	}
	for _, tc := range cases {
		got, ok := parseFreshnessDays(tc.raw)
		if got != tc.want || ok != tc.wantOK {
			t.Errorf("parseFreshnessDays(%q) = (%d, %v), want (%d, %v)", tc.raw, got, ok, tc.want, tc.wantOK)
		}
	}
}

func TestDisplayFreshnessDays(t *testing.T) {
	cases := []struct {
		in   int
		want int
	}{
		{settings.AgeNever, 0},
		{-5, 0},
		{0, 0},
		{1, 1},
		{30, 30},
	}
	for _, tc := range cases {
		if got := displayFreshnessDays(tc.in); got != tc.want {
			t.Errorf("displayFreshnessDays(%d) = %d, want %d", tc.in, got, tc.want)
		}
	}
}
