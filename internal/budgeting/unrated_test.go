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

// A budget needs the rate of what it counts, and of nothing else that was ever paid in its category.
func TestUnratedNamesOnlyWhatTheBudgetCounts(t *testing.T) {
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	paid := func(code string, on time.Time, change func(*domain.Transaction)) domain.Transaction {
		out := domain.Transaction{ID: code, AccountID: "joint", CategoryID: "food", Date: on, Amount: money.New(-100, code)}
		if change != nil {
			change(&out)
		}
		return out
	}
	shared := domain.Budget{ID: "b", CategoryID: "food", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: money.New(1000, "USD")}
	anas := shared
	anas.OwnerID, anas.Scope, anas.TrackedTags = "ana", domain.ScopeIndividual, []string{"trip"}
	two, err := money.NewRate(2, 1)
	if err != nil {
		t.Fatal(err)
	}
	carries, francs := shared, shared
	carries.Rollover, francs.Limit = true, money.New(1000, "CHF")

	for _, c := range []struct {
		name   string
		budget domain.Budget
		paid   domain.Transaction
		want   []string
	}{
		{"this month", shared, paid("JPY", day(10, 3), nil), []string{"JPY"}},
		{"its own limit", francs, paid("USD", day(10, 3), nil), []string{"CHF"}},
		{"with a rate", shared, paid("EUR", day(10, 3), nil), nil},
		{"last month", shared, paid("JPY", day(9, 3), nil), nil},
		{"last month, which is carried over", carries, paid("JPY", day(9, 3), nil), []string{"JPY"}},
		{"before anything is carried over", carries, paid("JPY", day(7, 3), nil), nil},
		{"dated ahead", shared, paid("JPY", day(10, 20), nil), nil},
		{"left out of reports", shared, paid("JPY", day(10, 3), func(x *domain.Transaction) { x.ExcludeFromReports = true }), nil},
		{"another category", shared, paid("JPY", day(10, 3), func(x *domain.Transaction) { x.CategoryID = "fun" }), nil},
		{"a part of a split payment", shared, paid("JPY", day(10, 3), func(x *domain.Transaction) {
			x.CategoryID, x.Splits = "", []domain.CategorySplit{{CategoryID: "fun", Amount: money.New(-40, "JPY")}, {CategoryID: "food", Amount: money.New(-60, "JPY")}}
		}), []string{"JPY"}},
		{"somebody else's", anas, paid("JPY", day(10, 3), func(x *domain.Transaction) { x.MemberID = "ben" }), nil},
		{"from the owner's account", anas, paid("JPY", day(10, 3), func(x *domain.Transaction) { x.AccountID = "anas" }), []string{"JPY"}},
		{"by its tag", anas, paid("JPY", day(10, 3), func(x *domain.Transaction) { x.CategoryID, x.Tags, x.MemberID = "fun", []string{"trip"}, "ana" }), []string{"JPY"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			in := ViewInput{
				Transactions: []domain.Transaction{c.paid}, Base: "USD",
				Rates:      currency.Rates{Base: "USD", Rates: map[string]money.Rate{"EUR": two}},
				Accounts:   []domain.Account{{ID: "joint", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared}, {ID: "anas", OwnerID: "ana", Scope: domain.ScopeIndividual}},
				Categories: []domain.Category{{ID: "food"}, {ID: "fun"}},
				Period:     ViewPeriod{Anchor: day(10, 10), Now: day(10, 10).Add(12 * time.Hour), WeekStart: time.Monday},
			}
			v := EvaluateViewBudget(c.budget, in)
			if got := in.Unrated(v); !slices.Equal(got, c.want) {
				t.Errorf("without a rate: %v, want %v", got, c.want)
			}
			if v.Valid != (c.want == nil) {
				t.Errorf("the budget has figures: %v (%v)", v.Valid, v.Error)
			}
		})
	}

	in := ViewInput{Transactions: []domain.Transaction{paid("JPY", day(9, 3), nil), paid("CHF", day(7, 3), nil)}, Base: "USD", Rates: currency.Rates{Base: "USD"},
		Period: ViewPeriod{Anchor: day(10, 10), Now: day(10, 10), WeekStart: time.Monday}}
	if got := in.UnratedLeftover(EvaluateViewBudget(shared, in)); !slices.Equal(got, []string{"JPY"}) {
		t.Errorf("what was left last month misses %v, want [JPY]", got)
	}
}
