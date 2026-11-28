// SPDX-License-Identifier: MIT

package app

import "testing"

func TestSettingsTabTransitionClass(t *testing.T) {
	cases := []struct {
		name string
		prev string
		next string
		want string
	}{
		{"initial mount fades gently", "", "household", "settings-tab-panel cf-tab-panel is-enter-fade"},
		{"same tab fades gently", "alerts", "alerts", "settings-tab-panel cf-tab-panel is-enter-fade"},
		{"moving right slides forward", "household", "prefs", "settings-tab-panel cf-tab-panel is-enter-next"},
		{"jumping right slides forward", "appearance", "advanced", "settings-tab-panel cf-tab-panel is-enter-next"},
		{"moving left slides backward", "cloud", "ai", "settings-tab-panel cf-tab-panel is-enter-prev"},
		{"jumping left to default slides backward", "data", "", "settings-tab-panel cf-tab-panel is-enter-prev"},
		{"unknown tab falls back to fade", "household", "unknown", "settings-tab-panel cf-tab-panel is-enter-fade"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := settingsTabTransitionClass(tc.prev, tc.next); got != tc.want {
				t.Errorf("settingsTabTransitionClass(%q, %q) = %q, want %q", tc.prev, tc.next, got, tc.want)
			}
		})
	}
}
