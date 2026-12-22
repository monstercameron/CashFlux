// SPDX-License-Identifier: MIT

package budgeting_test

import (
	"errors"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

type fixedFormulas struct{ err error }

func (f fixedFormulas) AmountMinor(string, domain.Budget) (int64, error) { return 300, f.err }
func (f fixedFormulas) Weight(string, domain.Budget) (int, error)        { return 2, f.err }

func TestStandingCoverShares(t *testing.T) {
	usd := func(n int64) money.Money { return money.New(n, "USD") }
	budgets := []domain.Budget{
		{ID: "a", Period: domain.PeriodMonthly, Limit: usd(math.MaxInt64)},
		{ID: "b", Period: domain.PeriodMonthly, Limit: usd(math.MaxInt64)},
		{ID: "small", Period: domain.PeriodMonthly, Limit: usd(100)},
		{ID: "euro", Period: domain.PeriodMonthly, Limit: money.New(100, "EUR")},
	}
	from := func(ids ...string) (out []domain.CoverShare) {
		for _, id := range ids {
			out = append(out, domain.CoverShare{BudgetID: id, Weight: 1})
		}
		return out
	}
	for name, test := range map[string]struct {
		cover    *domain.RecurringCover
		formulas fixedFormulas
		want     map[string]money.Money
		fail     bool
	}{
		"split equally":      {cover: &domain.RecurringCover{AmountMinor: 101, Sources: from("a", "b")}, want: map[string]money.Money{"a": usd(50), "b": usd(51)}},
		"nothing needed":     {cover: &domain.RecurringCover{Sources: from("a")}, want: map[string]money.Money{}},
		"formulas":           {cover: &domain.RecurringCover{AmountFormula: "x", Sources: []domain.CoverShare{{BudgetID: "a", WeightFormula: "y"}, {BudgetID: "b", Weight: 1}}}, want: map[string]money.Money{"a": usd(200), "b": usd(100)}},
		"formula that fails": {cover: &domain.RecurringCover{AmountMinor: 100, AmountFormula: "x", Sources: from("a")}, formulas: fixedFormulas{errors.New("no")}, fail: true},
		"weight that fails":  {cover: &domain.RecurringCover{AmountMinor: 100, Sources: []domain.CoverShare{{BudgetID: "a", WeightFormula: "y"}}}, formulas: fixedFormulas{errors.New("no")}, fail: true},
		"no cover":           {fail: true},
		"missing source":     {cover: &domain.RecurringCover{AmountMinor: 1, Sources: from("gone")}, fail: true},
		"source twice":       {cover: &domain.RecurringCover{AmountMinor: 1, Sources: from("a", "a")}, fail: true},
		"itself":             {cover: &domain.RecurringCover{AmountMinor: 1, Sources: from("to")}, fail: true},
		"another currency":   {cover: &domain.RecurringCover{AmountMinor: 1, Sources: from("euro")}, fail: true},
		"more than there is": {cover: &domain.RecurringCover{AmountMinor: 101, Sources: from("small")}, fail: true},
	} {
		t.Run(name, func(t *testing.T) {
			to := domain.Budget{ID: "to", Period: domain.PeriodMonthly, Limit: usd(10000), RecurringCover: test.cover}
			ledger := budgeting.NewNettedLedger([]domain.Transaction(nil), nil)
			day := time.Date(2026, 10, 19, 0, 0, 0, 0, time.UTC)
			in := budgeting.ViewInput{Ledger: &ledger, Rates: currency.Rates{Base: "USD"}, Base: "USD", Period: budgeting.ViewPeriod{Anchor: day, Now: day}}
			got, err := budgeting.StandingCoverShares(to, append(budgets, to), in, test.formulas)
			if (err != nil) != test.fail || !test.fail && !reflect.DeepEqual(got, test.want) {
				t.Errorf("got %v, %v, want %v", got, err, test.want)
			}
		})
	}
}
