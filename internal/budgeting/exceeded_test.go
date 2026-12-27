// SPDX-License-Identifier: MIT

package budgeting

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestNewlyOver(t *testing.T) {
	start := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 1, 0)
	spent := func(category string, cents int64, ccy string) domain.Transaction {
		return domain.Transaction{ID: category, AccountID: "a", CategoryID: category, Date: start.AddDate(0, 0, 3), Amount: money.New(-cents, ccy)}
	}
	in := func(transactions ...domain.Transaction) ViewInput {
		return ViewInput{Period: ResolveViewPeriod(start, end, start.AddDate(0, 0, 9), time.Sunday, time.Time{}), Transactions: transactions,
			Categories: []domain.Category{{ID: "food", Kind: domain.KindExpense}, {ID: "fun", Kind: domain.KindExpense}},
			Rates:      currency.Rates{Base: "USD"}, Base: "USD"}
	}
	budget := func(category string, cents int64) domain.Budget {
		return domain.Budget{ID: "for " + category, CategoryID: category, Period: domain.PeriodMonthly, Limit: money.New(cents, "USD")}
	}
	food, fun := budget("food", 10000), budget("fun", 5000)
	cases := []struct {
		name          string
		before, after []domain.Budget
		then, now     ViewInput
		want          []string
	}{
		{"spending goes over", []domain.Budget{food, fun}, []domain.Budget{food, fun}, in(spent("food", 9999, "USD")), in(spent("food", 10001, "USD")), []string{"for food"}},
		{"spending just reaches it", []domain.Budget{food}, []domain.Budget{food}, in(), in(spent("food", 10000, "USD")), nil},
		{"it was over already", []domain.Budget{food}, []domain.Budget{food}, in(spent("food", 10001, "USD")), in(spent("food", 20000, "USD")), nil},
		{"the limit goes down", []domain.Budget{food}, []domain.Budget{budget("food", 5000)}, in(spent("food", 6000, "USD")), in(spent("food", 6000, "USD")), []string{"for food"}},
		{"a new budget is over from the start", nil, []domain.Budget{fun}, in(spent("fun", 6000, "USD")), in(spent("fun", 6000, "USD")), []string{"for fun"}},
		{"the figure cannot be worked out", []domain.Budget{food}, []domain.Budget{food}, in(), in(spent("food", 20000, "EUR")), nil},
	}
	for _, c := range cases {
		if got := NewlyOver(c.before, c.then, c.after, c.now); !slices.Equal(got, c.want) {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
