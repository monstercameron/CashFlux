// SPDX-License-Identifier: MIT

package budgeting

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// What a budget in euros allows in dollars, once for good and once for a week, is rounded once: €40 a week at $2 are $346.67 a month
// and not twice €173.33, and €10 more for a week in a month of 31 days are $19.57 and not twice €9.78.
func TestAnAmountInAnotherCurrencyIsRoundedOnce(t *testing.T) {
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 2})}
	weekly := domain.Budget{ID: "w", Period: domain.PeriodWeekly, Limit: money.New(40_00, "EUR")}
	march, april := day(2026, time.March, 1), day(2026, time.April, 1)
	if got, err := PlanOf(weekly, march, april, rates); err != nil || got != money.New(346_67, "USD") {
		t.Errorf("a month allows %v, %v", got, err)
	}
	if got, err := NormalizeBudgets([]domain.Budget{weekly}, domain.PeriodMonthly, rates); err != nil || got.Total != money.New(346_67, "USD") {
		t.Errorf("a month is worth %v, %v", got.Total, err)
	}
	raise := func(rates currency.Rates) (money.Money, error) {
		return RaiseInWindow(weekly, money.New(10_00, "EUR"), day(2026, time.March, 8), day(2026, time.March, 15), march, april, rates)
	}
	if got, err := raise(rates); err != nil || got != money.New(19_57, "USD") {
		t.Errorf("the raise counts %v, %v", got, err)
	}
	if got, err := raise(currency.Rates{Base: "USD"}); err != nil || got != money.New(9_78, "EUR") {
		t.Errorf("without a rate the raise counts %v, %v", got, err)
	}
	if _, err := PlanOf(weekly, march, april, currency.Rates{Base: "USD"}); !currency.NoRate(err) {
		t.Errorf("without a rate the plan says %v", err)
	}
}
