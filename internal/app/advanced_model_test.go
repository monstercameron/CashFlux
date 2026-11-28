// SPDX-License-Identifier: MIT

package app

import "testing"

func TestAdvancedLockState(t *testing.T) {
	cases := []struct {
		name               string
		enabled, suspended bool
		wantTone           string
		wantTitle          string
		wantPill           string
	}{
		{"off", false, false, "neutral", "adv1.lockOffTitle", "adv1.lockOffPill"},
		{"off ignores suspended", false, true, "neutral", "adv1.lockOffTitle", "adv1.lockOffPill"},
		{"paused", true, true, "warn", "adv1.lockPausedTitle", "adv1.lockPausedPill"},
		{"active", true, false, "positive", "adv1.lockOnTitle", "adv1.lockOnPill"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tone, title, pill := advancedLockState(tc.enabled, tc.suspended)
			if tone != tc.wantTone || title != tc.wantTitle || pill != tc.wantPill {
				t.Fatalf("advancedLockState(%t, %t) = (%q, %q, %q), want (%q, %q, %q)",
					tc.enabled, tc.suspended, tone, title, pill, tc.wantTone, tc.wantTitle, tc.wantPill)
			}
		})
	}
}
