// SPDX-License-Identifier: MIT

package assistant

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestInsightsAvoidsRepeatedLedgerScansAndMatchesFullBooks verifies that tapping the Insights tab
// produces identical results to a full readBooks pass (including Month, Findings, Shifts with
// Purchases, and Habits) while reading the transactions table only once even when several
// categories shift upward in a 3,000-transaction household.
func TestInsightsAvoidsRepeatedLedgerScansAndMatchesFullBooks(t *testing.T) {
	f := kerneltest.New(t)
	today := time.Date(2026, time.December, 20, 12, 0, 0, 0, time.UTC)
	f.Clock.Set(today)

	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(500_000, "USD")},
	)
	cats := []domain.Category{
		{ID: "cat0", Name: "Groceries", Kind: domain.KindExpense},
		{ID: "cat1", Name: "Dining", Kind: domain.KindExpense},
		{ID: "cat2", Name: "Travel", Kind: domain.KindExpense},
		{ID: "cat3", Name: "Shopping", Kind: domain.KindExpense},
		{ID: "cat4", Name: "Utilities", Kind: domain.KindExpense},
		{ID: "inc", Name: "Salary", Kind: domain.KindIncome},
	}
	kerneltest.Seed(t, f, kernel.Categories, cats...)

	var txns []domain.Transaction
	// 10 years of background history (~2,900 transactions) + shifted current month across 5 categories.
	for i := range 2900 {
		day := today.AddDate(0, -4, -(i % 3400))
		txns = append(txns, domain.Transaction{
			ID:         fmt.Sprintf("hist-%05d", i),
			AccountID:  "chk",
			CategoryID: cats[i%5].ID,
			Date:       day,
			Payee:      fmt.Sprintf("Shop %d", i%30),
			Amount:     money.New(-2500, "USD"),
		})
	}
	// Prior 3 months: steady $100 per category + monthly payday.
	for m := 1; m <= 3; m++ {
		base := time.Date(2026, time.December-time.Month(m), 5, 0, 0, 0, 0, time.UTC)
		txns = append(txns, domain.Transaction{
			ID: fmt.Sprintf("pay-%d", m), AccountID: "chk", CategoryID: "inc", Date: base, Payee: "Employer", Amount: money.New(400_000, "USD"),
		})
		for c := range 5 {
			txns = append(txns, domain.Transaction{
				ID: fmt.Sprintf("prev-%d-%d", m, c), AccountID: "chk", CategoryID: cats[c].ID,
				Date: base.AddDate(0, 0, c+1), Payee: "Regular", Amount: money.New(-10_000, "USD"),
			})
		}
	}
	// Current month: spike all 5 categories to $300 so every category triggers a shift + Purchases count.
	for c := range 5 {
		txns = append(txns,
			domain.Transaction{
				ID: fmt.Sprintf("now-%d-a", c), AccountID: "chk", CategoryID: cats[c].ID,
				Date: time.Date(2026, time.December, 3+c, 0, 0, 0, 0, time.UTC), Payee: "Spike A", Amount: money.New(-20_000, "USD"),
			},
			domain.Transaction{
				ID: fmt.Sprintf("now-%d-b", c), AccountID: "chk", CategoryID: cats[c].ID,
				Date: time.Date(2026, time.December, 10+c, 0, 0, 0, 0, time.UTC), Payee: "Spike B", Amount: money.New(-10_000, "USD"),
			},
		)
	}
	kerneltest.Seed(t, f, kernel.Transactions, txns...)

	svc := New(f.Kernel).(service)
	ctx := t.Context()

	// Warm findings cache (as when the person is already on the Assistant page before tapping Insights).
	if _, err := svc.FindingsSummary(ctx); err != nil {
		t.Fatal(err)
	}

	got, err := svc.Insights(ctx)
	if err != nil {
		t.Fatalf("Insights: %v", err)
	}
	if len(got.Shifts) != 5 {
		t.Fatalf("expected 5 shifted categories, got %d", len(got.Shifts))
	}
	for _, sh := range got.Shifts {
		if sh.Purchases != 1 {
			t.Errorf("shift %s: Purchases = %d, want 1", sh.CategoryID, sh.Purchases)
		}
	}

	// Compare byte-for-byte with full readBooks evaluation.
	want, err := ask(ctx, svc, func(b *books) (Insights, error) {
		out := Insights{Today: b.Today, Empty: len(b.Accounts) == 0, CanEdit: svc.k.Allows(kernel.EditRecords)}
		var err error
		if out.Month, err = b.month(); err != nil {
			return out, err
		}
		found, err := b.findings()
		if err != nil {
			return out, err
		}
		out.Findings, out.Unchecked = found.list, found.unchecked
		if out.Shifts, err = b.shifts(); err != nil {
			return out, err
		}
		out.Habits, err = b.habits()
		return out, err
	})
	if err != nil {
		t.Fatalf("full readBooks Insights: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("lean Insights differs from full readBooks:\ngot:  %+v\nwant: %+v", got, want)
	}

	// Count allocations vs a single Transactions list read. Before the fix, Insights read the
	// 3,000-txn table 6 times (once in saving.Read + once per shifted category in purchases) and
	// built 6 full 10-year lookback books (~7x the cost of reading Transactions once).
	listAllocs := testing.AllocsPerRun(3, func() {
		_, err := kernel.Query(ctx, f.Kernel, func(r kernel.Reader) (int, error) {
			all, err := kernel.List(r, kernel.Transactions)
			return len(all), err
		})
		if err != nil {
			t.Fatal(err)
		}
	})
	insightsAllocs := testing.AllocsPerRun(3, func() {
		if _, err := svc.Insights(ctx); err != nil {
			t.Fatal(err)
		}
	})
	t.Logf("3000-txn listAllocs=%.0f insightsAllocs=%.0f (ratio=%.2fx)", listAllocs, insightsAllocs, insightsAllocs/max(listAllocs, 1))
	if insightsAllocs > listAllocs*2.0+2000 {
		t.Fatalf("Insights did %.0f allocations vs %.0f for one Transactions read (ratio %.2fx, limit 2.0x)",
			insightsAllocs, listAllocs, insightsAllocs/max(listAllocs, 1))
	}
}
