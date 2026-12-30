// SPDX-License-Identifier: MIT

package dashboard

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestForecastReusesBalancesAndHandlesFutureEntries verifies that Forecast produces exact
// 0/30/60/90-day totals with future-dated transactions while avoiding copying historical
// transactions into per-account slices.
func TestForecastReusesBalancesAndHandlesFutureEntries(t *testing.T) {
	f := kerneltest.New(t)
	today := time.Date(2026, time.December, 20, 12, 0, 0, 0, time.UTC)
	f.Clock.Set(today)

	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(500_000, "USD")},
		domain.Account{ID: "sav", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", OpeningBalance: money.New(100_000, "USD")},
	)
	rows := make([]domain.Transaction, 0, 3003)
	for i := range 3000 {
		rows = append(rows, domain.Transaction{
			ID:        fmt.Sprintf("hist-%05d", i),
			AccountID: "chk",
			Date:      today.AddDate(0, 0, -(i % 3650)),
			Amount:    money.New(-100, "USD"),
		})
	}
	// Future-dated transactions at +10, +45, +75 days.
	rows = append(rows,
		domain.Transaction{ID: "fut-10", AccountID: "chk", Date: today.AddDate(0, 0, 10), Amount: money.New(-5_000, "USD")},
		domain.Transaction{ID: "fut-45", AccountID: "chk", Date: today.AddDate(0, 0, 45), Amount: money.New(-7_000, "USD")},
		domain.Transaction{ID: "fut-75", AccountID: "sav", Date: today.AddDate(0, 0, 75), Amount: money.New(20_000, "USD")},
	)
	kerneltest.Seed(t, f, kernel.Transactions, rows...)

	ctx := t.Context()
	if _, err := kernel.Query(ctx, f.Kernel, func(r kernel.Reader) (struct{}, error) {
		facts, err := read(r, f.Clock.Now(), f.Today(), "")
		if err != nil {
			return struct{}{}, err
		}
		got, err := facts.forecast()
		if err != nil {
			return struct{}{}, err
		}
		// Base checking = 500_000 - 3000*100 = 200_000; savings = 100_000 -> total today = 300_000.
		if got.Today.Amount.Amount != 300_000 {
			t.Fatalf("Today = %d, want 300000", got.Today.Amount.Amount)
		}
		if got.In30.Amount.Amount != 295_000 {
			t.Fatalf("In30 = %d, want 295000", got.In30.Amount.Amount)
		}
		if got.In60.Amount.Amount != 288_000 {
			t.Fatalf("In60 = %d, want 288000", got.In60.Amount.Amount)
		}
		if got.In90.Amount.Amount != 308_000 {
			t.Fatalf("In90 = %d, want 308000", got.In90.Amount.Amount)
		}

		// Without copying historical transactions into byAcct, forecast allocates very little.
		allocs := testing.AllocsPerRun(5, func() {
			if _, err := facts.forecast(); err != nil {
				t.Fatal(err)
			}
		})
		t.Logf("3000-txn forecast allocs = %.0f", allocs)
		if allocs > 300 {
			t.Fatalf("forecast did %.0f allocations (limit 300)", allocs)
		}
		return struct{}{}, nil
	}); err != nil {
		t.Fatal(err)
	}
}

// TestHomeSharesTheSearchForCopies checks that Home counts copies from the answer that another page has
// already asked for, instead of comparing the whole ledger again on every visit.
func TestHomeSharesTheSearchForCopies(t *testing.T) {
	f := kerneltest.New(t)
	today := time.Date(2026, time.December, 20, 12, 0, 0, 0, time.UTC)
	f.Clock.Set(today)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"})
	entry := domain.Transaction{ID: "typed", AccountID: "chk", Payee: "Cafe", Date: today, Amount: money.New(-550, "USD"), Source: domain.TxnSourceManual}
	filed := entry
	filed.ID, filed.Source = "filed", domain.TxnSourceImported
	kerneltest.Seed(t, f, kernel.Transactions, entry, filed)
	if _, err := kernel.Query(t.Context(), f.Kernel, kernelread.KeptCopies); err != nil {
		t.Fatal(err)
	}
	needs, calls, err := kernel.CheckCachedDeps(t.Context(), f.Kernel, func(r kernel.Reader) ([]Need, error) {
		facts, err := read(r, f.Clock.Now(), f.Today(), "")
		if err != nil {
			return nil, err
		}
		return facts.unfinished()
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(needs, func(n Need) bool { return n.Kind == NeedCopies && n.Count == 1 }) {
		t.Errorf("Home does not say that one payment is there twice: %+v", needs)
	}
	if !slices.ContainsFunc(calls, func(c kernel.CheckedCall) bool { return c.Name == "kernelread.copies" && c.Hit }) {
		t.Errorf("Home searched for copies by itself: %+v", calls)
	}
}

// TestComingBackToHomeWritesNothing checks that a return to Home a moment later is no new record, which
// would be saved to disk and drop what other pages keep, while a later one and one after midnight are.
func TestComingBackToHomeWritesNothing(t *testing.T) {
	f := kerneltest.New(t)
	start := time.Date(2026, time.December, 20, 23, 50, 0, 0, time.UTC)
	f.Clock.Set(start)
	api := New(f.Kernel)
	kept := func() (hit bool) {
		t.Helper()
		_, calls, err := kernel.CheckCachedDeps(t.Context(), f.Kernel, kernelread.KeptCopies)
		if err != nil {
			t.Fatal(err)
		}
		return slices.ContainsFunc(calls, func(c kernel.CheckedCall) bool { return c.Name == "kernelread.copies" && c.Hit })
	}
	visit := func() int {
		t.Helper()
		receipt, err := api.Visit(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return len(receipt.Changes)
	}
	if visit() == 0 {
		t.Fatal("the first visit was not recorded")
	}
	kept()
	for _, step := range []struct {
		at     time.Duration
		writes bool
	}{{time.Minute, false}, {4 * time.Minute, false}, {6 * time.Minute, true}, {9 * time.Minute, false}, {10*time.Minute + time.Second, true}, {5 * time.Minute, true}} {
		f.Clock.Set(start.Add(step.at))
		wrote := visit() > 0
		if wrote != step.writes {
			t.Errorf("a visit %s after the first wrote: %t, want %t", step.at, wrote, step.writes)
		}
		if got := kept(); got == wrote {
			t.Errorf("a visit %s after the first left what other pages keep: %t", step.at, got)
		}
	}
}
