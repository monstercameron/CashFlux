// SPDX-License-Identifier: MIT

package device_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// A household can begin with something else than an account. The sample does not replace it without a copy.
func TestACopyOfAHouseholdWithoutAccounts(t *testing.T) {
	day := time.Date(2026, 5, 4, 0, 0, 0, 0, time.UTC)
	for name, add := range map[string]func(f *fixture) error{
		"a bill": func(f *fixture) error {
			return f.app.PutRecurring(domain.Recurring{ID: "rent", Label: "Rent", Amount: money.New(-90000, "USD"), Cadence: domain.CadenceMonthly, NextDue: day})
		},
		"a trip": func(f *fixture) error {
			return f.app.Store().PutEvent(domain.Event{ID: "trip", Name: "Trip", Start: day, CreatedAt: day})
		},
		"a to-do": func(f *fixture) error {
			return f.app.PutTask(domain.Task{ID: "call", Title: "Call the bank", Status: domain.StatusOpen, Priority: domain.PriorityMedium})
		},
		"a second person": func(f *fixture) error { return f.app.PutMember(domain.Member{ID: "tom", Name: "Tom"}) },
	} {
		t.Run(name, func(t *testing.T) {
			f := home(t)
			ok(t, f.AddBook(t.Context(), "new", "New")) // an empty one
			ok(t, add(f))
			kept := must(t, f.StartSample)
			if kept == nil {
				t.Fatal("no copy was kept")
			}
		})
	}
}
