// SPDX-License-Identifier: MIT

package ui

import "testing"

func TestExpandableWindow(t *testing.T) {
	cases := []struct {
		name      string
		total     int
		limit     int
		expanded  bool
		wantShown int
		wantHid   int
		wantTog   bool
	}{
		{"empty", 0, 4, false, 0, 0, false},
		{"below limit", 3, 4, false, 3, 0, false},
		{"equal limit", 4, 4, false, 4, 0, false},
		{"above limit collapsed", 20, 4, false, 4, 16, true},
		{"above limit expanded", 20, 4, true, 20, 0, true},
		{"non-positive limit shows all", 10, 0, false, 10, 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			shown, hid, tog := ExpandableWindow(tc.total, tc.limit, tc.expanded)
			if shown != tc.wantShown || hid != tc.wantHid || tog != tc.wantTog {
				t.Errorf("ExpandableWindow(%d,%d,%v) = (%d,%d,%v), want (%d,%d,%v)",
					tc.total, tc.limit, tc.expanded, shown, hid, tog, tc.wantShown, tc.wantHid, tc.wantTog)
			}
		})
	}
}
