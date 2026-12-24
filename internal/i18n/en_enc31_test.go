// SPDX-License-Identifier: MIT

package i18n

import "testing"

func TestProtectedGateEnglishActions(t *testing.T) {
	bundle := DefaultBundle()
	for key, want := range map[string]string{
		"enc31.title":        "CashFlux couldn't open your protected data",
		"enc31.unlockTitle":  "Unlock CashFlux",
		"enc31.openingTitle": "Opening CashFlux",
		"enc31.unlock":       "Unlock",
		"enc31.recovery":     "Use recovery key",
		"enc31.help":         "Get help",
		"enc31.newerVersion": "Your saved data was written by a newer version of CashFlux. Update CashFlux to open it. Your saved data is being kept.",
	} {
		if got := bundle.T(English, key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
}
