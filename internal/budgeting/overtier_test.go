// SPDX-License-Identifier: MIT

package budgeting

import "testing"

func TestOverTierClass(t *testing.T) {
	cases := map[OverTier]string{
		OverNone:     "",
		OverMild:     "over-mild",
		OverModerate: "over-mod",
		OverSevere:   "over-severe",
	}
	for tier, want := range cases {
		if got := tier.Class(); got != want {
			t.Errorf("%v.Class() = %q, want %q", tier, got, want)
		}
	}
}
