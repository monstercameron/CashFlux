// SPDX-License-Identifier: MIT

package transactions

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestNextBillDayStrictlyAfterToday(t *testing.T) {
	today := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		day  time.Time
		want string
	}{
		{"zero day falls back to tomorrow", time.Time{}, "2026-12-27"},
		{"past charge advances to next month", time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC), "2027-01-11"},
		{"recent charge advances to next month", time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC), "2027-01-24"},
		{"today advances to next month", today, "2027-01-26"},
		{"older month advances repeatedly", time.Date(2026, 10, 15, 0, 0, 0, 0, time.UTC), "2027-01-15"},
		{"future date stays unchanged", time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC), "2027-01-05"},
		{"jan 31 keeps 31st in december", time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC), "2026-12-31"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := nextBillDay(tc.day, today)
			if !got.After(today) {
				t.Fatalf("nextBillDay(%v, %v) = %v, not strictly after today", tc.day, today, got)
			}
			if got.Format(time.DateOnly) != tc.want {
				t.Errorf("nextBillDay(%v, %v) = %s, want %s", tc.day, today, got.Format(time.DateOnly), tc.want)
			}
		})
	}
	// Clamping in February without losing the 31st day-of-month anchor.
	febToday := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	if got := nextBillDay(time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC), febToday).Format(time.DateOnly); got != "2026-02-28" {
		t.Errorf("jan 31 from feb 1 = %s, want 2026-02-28", got)
	}
	marToday := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	if got := nextBillDay(time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC), marToday).Format(time.DateOnly); got != "2026-03-31" {
		t.Errorf("jan 31 from mar 1 = %s, want 2026-03-31", got)
	}
}

func TestDetailsPopulatesNextBillDay(t *testing.T) {
	ctx := t.Context()
	f := kerneltest.New(t)
	f.Clock.Set(time.Date(2026, time.December, 26, 12, 0, 0, 0, time.UTC))
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{
			ID: "t1", AccountID: "chk", Payee: "Gym",
			Date:   time.Date(2026, time.December, 11, 0, 0, 0, 0, time.UTC),
			Amount: money.New(-8500, "USD"),
		},
	)
	d, err := New(f.Kernel).Transaction(ctx, "t1")
	if err != nil {
		t.Fatal(err)
	}
	if got := d.NextBillDay.Format(time.DateOnly); got != "2027-01-11" {
		t.Fatalf("Details.NextBillDay = %s, want 2027-01-11", got)
	}
}
