// SPDX-License-Identifier: MIT

package recurring

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// TestMatchMarkedSpreadSkipsExcludedFromReports verifies F4:
// an ExcludeFromReports transaction closer to the due date never steals the MarkPaid match
// from the real payment (avoiding a $600 double-count).
func TestMatchMarkedSpreadSkipsExcludedFromReports(t *testing.T) {
	f, api := setup(t, domain.Recurring{
		ID: "ins", Label: "Insurance", Amount: usd(-600_00),
		Cadence: domain.CadenceYearly, NextDue: day(3, 28),
		AccountID: "chk", CategoryID: "home",
		SmoothIntoBudgets: true, CreatedAt: day(1, 2),
	})
	mustDo(t, f, func(tx *kernel.Tx) error {
		if err := kernel.Put(tx, kernel.Categories, domain.Category{ID: "home", Name: "Home", Kind: domain.KindExpense}); err != nil {
			return err
		}
		// Closer to Mar 28, but excluded from reports.
		if err := kernel.Create(tx, kernel.Transactions, domain.Transaction{
			ID: "excl", AccountID: "chk", Date: day(3, 29), Payee: "Allied Old",
			CategoryID: "home", Amount: usd(-600_00), ExcludeFromReports: true,
		}); err != nil {
			return err
		}
		// Real payment on Apr 2.
		return kernel.Create(tx, kernel.Transactions, domain.Transaction{
			ID: "real", AccountID: "chk", Date: day(4, 2), Payee: "Allied Mutual",
			CategoryID: "home", Amount: usd(-600_00),
		})
	})
	if _, err := api.MarkPaid(t.Context(), "recurring:ins", day(3, 28)); err != nil {
		t.Fatal(err)
	}
	if got := links(t, f); got["ins|2026-03-28"] != "real" {
		t.Fatalf("expected real payment matched to ins|2026-03-28 (skipping excluded), got %+v", got)
	}
}
