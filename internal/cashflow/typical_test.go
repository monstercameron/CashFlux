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
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 2})}
	for name, tc := range map[string]struct {
		txns    []domain.Transaction
		want    int64
		months  int
		missing []string
	}{
		"nothing recorded":     {nil, 0, 0, nil},
		"only this month":      {[]domain.Transaction{on(3, 1, -500, "USD")}, 0, 0, nil},
		"a month cut short":    {[]domain.Transaction{on(2, 26, -500, "USD"), on(3, 1, -900, "USD")}, 0, 0, nil},
		"one month":            {[]domain.Transaction{on(2, 1, -500, "USD"), on(3, 1, -900, "USD")}, 500, 1, nil},
		"after one cut short":  {[]domain.Transaction{on(1, 28, -9000, "USD"), on(2, 28, -500, "USD")}, 500, 1, nil},
		"a month without cost": {[]domain.Transaction{on(1, 1, 4000, "USD"), on(2, 28, -501, "USD")}, 251, 2, nil},
		"three of many": {[]domain.Transaction{old, on(1, 1, -100, "EUR"), on(2, 28, -100, "USD"), hidden, on(2, 3, -5, "JPY")},
			100, 3, []string{"JPY"}},
	} {
		got, err := Typical(tc.txns, nil, rates, now, 3, Cards{})
		if err != nil || got.Spending.Amount != tc.want || got.Months != tc.months || got.Known() != (tc.months > 0) || !slices.Equal(got.Missing, tc.missing) {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	if _, err := Typical([]domain.Transaction{on(2, 1, -math.MaxInt64, "USD"), on(2, 1, -1, "USD")}, nil, rates, now, 3, Cards{}); err == nil {
		t.Error("an amount that does not fit was accepted")
	}
}

func TestAMonthCostsItsLoanPayments(t *testing.T) {
	at := func(month time.Month, account string, amount int64, to string) domain.Transaction {
		return domain.Transaction{AccountID: account, TransferAccountID: to, Amount: money.New(amount, "USD"),
			Date: time.Date(2026, month, 1, 0, 0, 0, 0, time.UTC)}
	}
	accounts := []domain.Account{{ID: "bank", Type: domain.TypeChecking}, {ID: "home", Type: domain.TypeMortgage},
		{ID: "old", Type: domain.TypeLoan}, {ID: "card", Type: domain.TypeCreditCard}}
	txns := []domain.Transaction{
		at(1, "bank", 400000, ""), at(1, "bank", -250000, ""),
		at(1, "bank", -150000, "home"), at(1, "home", 150000, "bank"),
		at(1, "home", -90000, ""),     // interest the payment covers
		at(1, "bank", -30000, "card"), // what was bought is spending already
		at(1, "home", -700000, "old"), // one loan replaced by another
		at(2, "bank", -1, "home"),     // rounded once: half a unit away from zero
	}
	got, err := Typical(txns, accounts, currency.Rates{Base: "USD"}, time.Date(2026, 3, 9, 0, 0, 0, 0, time.UTC), 3, Cards{})
	if err != nil || got.Months != 2 || got.Income.Amount != 200000 || got.Spending.Amount != 170000 || got.Cost.Amount != 200001 {
		t.Errorf("%+v, %v", got, err)
	}
	if len(got.Flows) != 2 || got.Flows[0].Income.Amount != 400000 || got.Flows[0].Spending.Amount != 340000 || got.Flows[0].To.Day() != 31 {
		t.Errorf("by month: %+v", got.Flows)
	}
	txns = append(txns, domain.Transaction{AccountID: "bank", TransferAccountID: "home", Amount: money.New(-5, "CHF"), Date: txns[0].Date})
	if got, err = Typical(txns, accounts, currency.Rates{Base: "USD"}, got.Flows[1].To.AddDate(0, 0, 1), 3, Cards{}); err != nil || !slices.Equal(got.Missing, []string{"CHF"}) {
		t.Errorf("a payment without a rate: %+v, %v", got, err)
	}
	for _, tc := range []struct {
		cash, cost, tenths int64
		known              bool
	}{{1200000, 400000, 30, true}, {1199999, 400000, 29, true}, {-5, 400000, 0, true}, {5, 0, 0, false}} {
		if tenths, known, err := MonthsCovered(money.New(tc.cash, "USD"), money.New(tc.cost, "USD")); err != nil || tenths != tc.tenths || known != tc.known {
			t.Errorf("%+v: %d %v %v", tc, tenths, known, err)
		}
	}
}

func TestOnlyWholeMonthsAreLookedAt(t *testing.T) {
	on := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	for _, tt := range []struct {
		first, from time.Time
		most, count int
	}{
		{time.Time{}, on(6, 1), 3, 0}, {on(6, 1), on(6, 1), 3, 0}, {on(5, 2), on(6, 1), 3, 0}, {on(5, 1), on(5, 1), 3, 1},
		{on(4, 30), on(5, 1), 3, 1}, {on(3, 15), on(4, 1), 3, 2}, {on(3, 1), on(3, 1), 3, 3}, {on(1, 1), on(3, 1), 3, 3}, {on(1, 1), on(6, 1), 0, 0}, {on(8, 1), on(6, 1), 3, 0},
	} {
		if from, end, count := WholeMonths(tt.first, on(6, 20), tt.most); from != tt.from || end != on(6, 1) || count != tt.count {
			t.Errorf("records from %v: %d months from %v to %v, want %d from %v", tt.first, count, from, end, tt.count, tt.from)
		}
	}
}
