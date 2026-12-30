// SPDX-License-Identifier: MIT

package cashflow

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func txn(minor int64, cur string, date time.Time) domain.Transaction {
	return domain.Transaction{Amount: money.New(minor, cur), Date: date}
}

func TestTrailingMonthly(t *testing.T) {
	now := time.Date(2026, time.July, 19, 12, 0, 0, 0, time.UTC)
	d := func(m time.Month, day int) time.Time { return time.Date(2026, m, day, 0, 0, 0, 0, time.UTC) }
	rates := currency.Rates{Base: "USD"}
	txns := []domain.Transaction{
		// Trailing whole months are April, May, June (the current month, July, is excluded).
		txn(600000, "USD", d(time.April, 1)),  // income
		txn(-300000, "USD", d(time.April, 5)), // expense
		txn(600000, "USD", d(time.May, 1)),
		txn(-300000, "USD", d(time.May, 5)),
		txn(600000, "USD", d(time.June, 1)),
		txn(-300000, "USD", d(time.June, 5)),
		// A transfer must be ignored entirely (moves money, not income/expense).
		{Amount: money.New(-999999, "USD"), Date: d(time.June, 10), TransferAccountID: "acct-2"},
		// The current month is outside the trailing window and must not count.
		txn(999999, "USD", d(time.July, 2)),
		// Too old (before April) — outside the 3-month window.
		txn(999999, "USD", d(time.March, 2)),
	}
	got, err := TrailingMonthly(txns, rates, now, DefaultTrailingMonths)
	if err != nil || got.Income != 600000 || got.Spending != 300000 || !got.Known() {
		t.Fatalf("average month = %+v, %v, want 600000 in and 300000 out", got, err)
	}
}

// 100 dollars and 50,000 yen were spent. Without a rate for the yen nobody can say what a month costs, and
// 33.33 dollars, a third of the dollars alone, would be wrong. Yen from before the three months do not matter.
func TestTrailingMonthlyNamesACurrencyWithoutRate(t *testing.T) {
	now := time.Date(2026, time.July, 19, 12, 0, 0, 0, time.UTC)
	d := func(m time.Month, day int) time.Time { return time.Date(2026, m, day, 0, 0, 0, 0, time.UTC) }
	rates := currency.Rates{Base: "USD"}
	dollars, yen := txn(-10000, "USD", d(time.April, 1)), txn(-50000, "JPY", d(time.May, 5))
	got, err := TrailingMonthly([]domain.Transaction{dollars, yen}, rates, now, DefaultTrailingMonths)
	if err != nil || got.Known() || !slices.Equal(got.Missing, []string{"JPY"}) || got.Spending != 0 {
		t.Errorf("average month = %+v, %v, want nothing but the missing JPY", got, err)
	}
	yen.Date = d(time.March, 5)
	got, err = TrailingMonthly([]domain.Transaction{yen, dollars}, rates, now, DefaultTrailingMonths)
	if err != nil || !got.Known() || got.Spending != 3333 {
		t.Errorf("average month = %+v, %v, want 3333 spent", got, err)
	}
}

func TestTrailingMonthlyWithMoreSpentThanCameIn(t *testing.T) {
	now := time.Date(2026, time.July, 19, 12, 0, 0, 0, time.UTC)
	d := func(m time.Month, day int) time.Time { return time.Date(2026, m, day, 0, 0, 0, 0, time.UTC) }
	rates := currency.Rates{Base: "USD"}
	txns := []domain.Transaction{
		txn(100000, "USD", d(time.June, 1)),
		txn(-450000, "USD", d(time.June, 5)),
	}
	// Only one month has activity but it averages over 3 → still negative.
	if got, err := TrailingMonthly(txns, rates, now, DefaultTrailingMonths); err != nil || got.Income >= got.Spending {
		t.Fatalf("average month = %+v, %v, want more spent than came in", got, err)
	}
}

func TestTrailingMonthlyClampsMonths(t *testing.T) {
	now := time.Date(2026, time.July, 19, 12, 0, 0, 0, time.UTC)
	rates := currency.Rates{Base: "USD"}
	// months < 1 is clamped to 1 (June only).
	txns := []domain.Transaction{txn(500000, "USD", time.Date(2026, time.June, 1, 0, 0, 0, 0, time.UTC))}
	if got, err := TrailingMonthly(txns, rates, now, 0); err != nil || got.Income != 500000 {
		t.Fatalf("average month = %+v, %v, want 500000 in", got, err)
	}
}
