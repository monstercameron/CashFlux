// SPDX-License-Identifier: MIT

package syncstate

import "testing"

func TestPullWorthRepeatingOnlyWhenTheAccountArrivedMidFlight(t *testing.T) {
	cases := []struct {
		name, requested, current string
		want                     bool
	}{
		{"account confirmed while the pull was out", "", "u1", true},
		{"still unknown", "", "", false},
		{"signed out meanwhile", "u1", "", false},
		{"switched accounts", "u1", "u2", false},
		{"unchanged account", "u1", "u1", false},
		{"blank counts as unknown", "  ", "u1", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := PullWorthRepeating(tc.requested, tc.current); got != tc.want {
				t.Fatalf("PullWorthRepeating(%q, %q) = %v, want %v", tc.requested, tc.current, got, tc.want)
			}
		})
	}
}
