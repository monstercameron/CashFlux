// SPDX-License-Identifier: MIT

package valuation

import (
	"math"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func snap(id string, minor int64, y int, m time.Month, d int) domain.BalanceSnapshot {
	return domain.BalanceSnapshot{ID: id, BalanceMinor: minor, AsOf: time.Date(y, m, d, 0, 0, 0, 0, time.UTC)}
}

func TestMonthToDateChange(t *testing.T) {
	now := time.Date(2026, time.July, 15, 12, 0, 0, 0, time.UTC)
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }

	tests := []struct {
		name    string
		snaps   []domain.BalanceSnapshot
		current money.Money
		wantOK  bool
		want    int64
	}{
		{
			name:   "no snapshots",
			snaps:  nil,
			wantOK: false,
		},
		{
			// Baseline is the last snapshot at/before July 1 (the June 30 one, 30000),
			// carried forward; current 32000 → +2000.
			name: "carry-forward from before month start",
			snaps: []domain.BalanceSnapshot{
				snap("a", 28000_00, 2026, time.May, 1),
				snap("b", 30000_00, 2026, time.June, 30),
				snap("c", 31000_00, 2026, time.July, 10),
			},
			current: usd(32000_00),
			wantOK:  true,
			want:    2000_00,
		},
		{
			// History began this month (no snapshot <= July 1): baseline is the
			// earliest snapshot (26000 on July 6); current 24000 → -2000.
			name: "fallback to earliest when all within month",
			snaps: []domain.BalanceSnapshot{
				snap("a", 26000_00, 2026, time.July, 6),
				snap("b", 24000_00, 2026, time.July, 6),
			},
			current: usd(24000_00),
			wantOK:  true,
			want:    -2000_00,
		},
		{
			// A snapshot exactly on the first of the month counts as the baseline.
			name: "snapshot on the first is the baseline",
			snaps: []domain.BalanceSnapshot{
				snap("a", 50000_00, 2026, time.July, 1),
				snap("b", 55000_00, 2026, time.July, 12),
			},
			current: usd(55000_00),
			wantOK:  true,
			want:    5000_00,
		},
		{
			name: "no change",
			snaps: []domain.BalanceSnapshot{
				snap("a", 10000_00, 2026, time.June, 1),
			},
			current: usd(10000_00),
			wantOK:  true,
			want:    0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := MonthToDateChange(tt.snaps, nil, tt.current, now)
			if ok != tt.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tt.wantOK)
			}
			if !ok {
				return
			}
			if got.Amount != tt.want {
				t.Errorf("change = %d, want %d", got.Amount, tt.want)
			}
			if got.Currency != "USD" {
				t.Errorf("currency = %q, want USD", got.Currency)
			}
		})
	}
}

func TestMonthToDateChangeUnsorted(t *testing.T) {
	// Snapshots given newest-first must yield the same result as oldest-first.
	now := time.Date(2026, time.July, 15, 0, 0, 0, 0, time.UTC)
	snaps := []domain.BalanceSnapshot{
		snap("c", 31000_00, 2026, time.July, 10),
		snap("a", 28000_00, 2026, time.May, 1),
		snap("b", 30000_00, 2026, time.June, 30),
	}
	got, ok := MonthToDateChange(snaps, nil, money.New(32000_00, "USD"), now)
	if !ok || got.Amount != 2000_00 {
		t.Fatalf("got (%d, %v), want (200000, true)", got.Amount, ok)
	}
}

// A fund opened with $10,000.00 in January that gets $500.00 on the 5th of every month.
func TestTheMonthHasOnlyTheMoneyOfTheMonth(t *testing.T) {
	now := time.Date(2026, time.July, 15, 0, 0, 0, 0, time.UTC)
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	opened := []domain.BalanceSnapshot{snap("a", 10_000_00, 2026, time.January, 1)}
	var paid []domain.Transaction
	for m := time.January; m <= time.July; m++ {
		paid = append(paid, domain.Transaction{Date: time.Date(2026, m, 5, 0, 0, 0, 0, time.UTC), Amount: usd(500_00)})
	}
	euros := snap("a", 1, 2026, time.January, 1)
	euros.Currency = "EUR"
	for _, tt := range []struct {
		name    string
		snaps   []domain.BalanceSnapshot
		txns    []domain.Transaction
		current money.Money
		want    int64
		ok      bool
	}{
		{"a payment in", opened, paid, usd(13_500_00), 500_00, true},
		{"a payment in and a new value", append(opened, snap("b", 10_200_00, 2026, time.July, 10)), paid, usd(13_700_00), 700_00, true},
		{"a value corrected on the same day", append(opened, snap("b", 100_000_00, 2026, time.June, 30), snap("c", 10_100_00, 2026, time.June, 30)), paid, usd(13_600_00), 500_00, true},
		{"a payment on the first of the month", opened, []domain.Transaction{{Date: time.Date(2026, time.July, 1, 0, 0, 0, 0, time.UTC), Amount: usd(500_00)}}, usd(10_500_00), 500_00, true},
		{"a value in another currency", []domain.BalanceSnapshot{euros}, nil, usd(1), 0, false},
		{"a payment in another currency", opened, []domain.Transaction{{Date: now.AddDate(0, -1, 0), Amount: money.New(1, "EUR")}}, usd(1), 0, false},
		{"too large", []domain.BalanceSnapshot{snap("a", math.MinInt64, 2026, time.January, 1)}, nil, usd(1), 0, false},
	} {
		got, ok := MonthToDateChange(tt.snaps, tt.txns, tt.current, now)
		if ok != tt.ok || (ok && got != usd(tt.want)) {
			t.Errorf("%s: %v, %t, want %d, %t", tt.name, got, ok, tt.want, tt.ok)
		}
	}
}
