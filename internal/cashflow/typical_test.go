// SPDX-License-Identifier: MIT

package cashflow

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestTypicalAveragesOnlyMonthsWithRecords(t *testing.T) {
	now := time.Date(2026, 3, 18, 0, 0, 0, 0, time.UTC)
	on := func(month time.Month, day int, amount int64, code string) domain.Transaction {
		return domain.Transaction{Date: time.Date(2026, month, day, 0, 0, 0, 0, time.UTC), Amount: money.New(amount, code)}
	}
	old := on(1, 1, -99999, "USD")
	old.Date = time.Date(2025, 11, 30, 0, 0, 0, 0, time.UTC)
	hidden := on(2, 5, -777, "USD")
	hidden.ExcludeFromReports = true
	rates := currency.Rates{Base: "USD", Rates: map[string]float64{"EUR": 2}}
	for name, tc := range map[string]struct {
		txns    []domain.Transaction
		want    int64
		months  int
		missing []string
	}{
		"nothing recorded":     {nil, 0, 0, nil},
		"only this month":      {[]domain.Transaction{on(3, 1, -500, "USD")}, 0, 0, nil},
		"one month":            {[]domain.Transaction{on(2, 20, -500, "USD"), on(3, 1, -900, "USD")}, 500, 1, nil},
		"a month without cost": {[]domain.Transaction{on(1, 31, 4000, "USD"), on(2, 28, -501, "USD")}, 251, 2, nil},
		"three of many": {[]domain.Transaction{old, on(1, 1, -100, "EUR"), on(2, 28, -100, "USD"), hidden, on(2, 3, -5, "JPY")},
			100, 3, []string{"JPY"}},
	} {
		got, err := Typical(tc.txns, rates, now, 3)
		if err != nil || got.Spending.Amount != tc.want || got.Months != tc.months || got.Known() != (tc.months > 0) || !slices.Equal(got.Missing, tc.missing) {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	if _, err := Typical([]domain.Transaction{on(2, 1, -math.MaxInt64, "USD"), on(2, 1, -1, "USD")}, rates, now, 3); err == nil {
		t.Error("an amount that does not fit was accepted")
	}
}
