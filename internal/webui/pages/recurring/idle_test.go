// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package recurring_test

import (
	"slices"
	"strings"
	"testing"

	page "github.com/monstercameron/CashFlux/internal/webui/pages/recurring"
)

// Opening /recurring starts Review in parallel with Page and skips Choices until the filter drawer
// is opened or an account/budget filter is already active in the address.
func TestOpenDefersChoicesUntilFiltersOpenOrActive(t *testing.T) {
	app, base := seedLargeRecurringApp(t, 300)
	spy := &spyRecurringAPI{API: base}
	s := app.Open(t, "/recurring", "/recurring", onPhone(spy), page.Copy)
	s.WaitFor("recurring rows", func() bool {
		return strings.Contains(s.Text(), "City Power") && len(s.QueryAll("[data-row]")) > 0
	})
	s.Flush()
	calls := spy.snapshot()
	if !slices.Contains(calls, "Review()") {
		t.Fatalf("expected Review() to run on open, got %v", calls)
	}
	if slices.Contains(calls, "Choices()") {
		t.Fatalf("unexpected Choices() on initial open without filters: %v", calls)
	}
	// Opening the filter drawer triggers Choices() on demand.
	s.Press("button", "Filters")
	s.WaitFor("choices loaded in filter drawer", func() bool {
		return slices.Contains(spy.snapshot(), "Choices()") && strings.Contains(s.Text(), "Everyday Checking")
	})

	// Navigating with an active account filter loads Choices() immediately so the chip names the account.
	spyFiltered := &spyRecurringAPI{API: base}
	s2 := app.Open(t, "/recurring", "/recurring?account=checking", onPhone(spyFiltered), page.Copy)
	s2.WaitFor("account filter chip", func() bool {
		return slices.Contains(spyFiltered.snapshot(), "Choices()") && strings.Contains(s2.Text(), "Everyday Checking")
	})
}
