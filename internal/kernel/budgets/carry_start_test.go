// SPDX-License-Identifier: MIT

package budgets_test

import (
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func TestAssumedCarryStartBoundsAndValidation(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	f := kerneltest.New(t)
	f.Clock.Set(now)
	api := budgets.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "c", Name: "C", Kind: domain.KindExpense})
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared, OpeningBalance: usd(10000_00)})
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "first", AccountID: "chk", CategoryID: "c", Date: time.Date(2026, 9, 5, 0, 0, 0, 0, time.UTC), Amount: usd(-100)},
	)
	for _, tc := range []struct {
		id       string
		period   domain.Period
		wantFrom string
		wantTo   string
	}{
		{"m", domain.PeriodMonthly, "2026-11-01", "2026-11-30"},
		{"w", domain.PeriodWeekly, "2026-12-13", "2026-12-19"},
		{"q", domain.PeriodQuarterly, "2026-07-01", "2026-09-30"},
		{"y", domain.PeriodYearly, "2025-01-01", "2025-12-31"},
	} {
		kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{
			ID: tc.id, Name: tc.id, CategoryID: "c", Period: tc.period, Limit: usd(100_00),
			OwnerID: budgets.Shared, Scope: domain.ScopeShared, Rollover: true,
		})
		why, err := api.Why(t.Context(), tc.id, time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		if !why.Line.CarryStartAssumed {
			t.Fatalf("%s: CarryStartAssumed = false, want true", tc.id)
		}
		if gotF, gotT := why.Line.CarryAssumedFrom.Format(time.DateOnly), why.Line.CarryAssumedTo.Format(time.DateOnly); gotF != tc.wantFrom || gotT != tc.wantTo {
			t.Errorf("%s: assumed span = %s..%s, want %s..%s", tc.id, gotF, gotT, tc.wantFrom, tc.wantTo)
		}
	}

	// Refuse future day.
	_, err := api.StartCarryOver(t.Context(), "m", time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC))
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) || len(invalid.Problems) == 0 || invalid.Problems[0].Code != budgets.ProblemFutureDay {
		t.Fatalf("future StartCarryOver = %v, want InvalidError(%s)", err, budgets.ProblemFutureDay)
	}

	// Clamp a day before the first record to the period containing the first record (Sep 2026).
	if _, err := api.StartCarryOver(t.Context(), "m", time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if got := stored(t, f, "m").RolloverStart.Format(time.DateOnly); got != "2026-09-01" {
		t.Errorf("clamped RolloverStart = %s, want 2026-09-01", got)
	}
}
