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

func everydayInput(amount money.Money, spent ...money.Money) ViewInput {
	in := ViewInput{HouseholdMethod: MethodFlex, Rates: currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.25})}, Base: "USD",
		Categories: []domain.Category{{ID: "food", Kind: domain.KindExpense}},
		Period:     ViewPeriod{Anchor: day(2026, time.March, 20), Now: day(2026, time.March, 20).Add(12 * time.Hour)}}
	in.Everyday, _ = ReadFlexPlan("", amount)
	for i, m := range spent {
		in.Transactions = append(in.Transactions, domain.Transaction{ID: string(rune('a' + i)), AccountID: "chk", CategoryID: "food", Date: day(2026, time.March, 2+i), Amount: m.Neg()})
	}
	return in
}

func TestEverydayBudget(t *testing.T) {
	usd := func(cents int64) money.Money { return money.New(cents, "USD") }
	for name, c := range map[string]struct {
		in     ViewInput
		state  State
		left   int64
		noRate []string
		broken bool
	}{
		"fine":             {in: everydayInput(usd(400_00), usd(100_00), money.New(80_00, "EUR")), state: StateOK, left: 200_00},
		"nearly gone":      {in: everydayInput(usd(210_00), usd(200_00)), state: StateNear, left: 10_00},
		"over":             {in: everydayInput(usd(150_00), usd(200_00)), state: StateOver, left: -50_00},
		"with francs":      {in: everydayInput(usd(400_00), usd(100_00), money.New(10_00, "CHF")), state: StateOK, left: 300_00, noRate: []string{"CHF"}},
		"amount in francs": {in: everydayInput(money.New(400_00, "CHF"), usd(100_00)), noRate: []string{"CHF"}, broken: true},
	} {
		v, ok := c.in.EverydayBudget()
		if !ok || v.Valid == c.broken || !slices.Equal(v.NoRate, c.noRate) || v.Budget.ID != EverydayID {
			t.Errorf("%s: %+v, %v", name, v, ok)
			continue
		}
		if !c.broken && (v.Status.State != c.state || v.Status.Remaining.Amount != c.left || v.Status.Budget.ID != EverydayID) {
			t.Errorf("%s: %+v, want %s with %d left", name, v.Status, c.state, c.left)
		}
	}
	if v, ok := everydayInput(usd(0), usd(100_00)).EverydayBudget(); ok {
		t.Errorf("a month without an amount has the budget %+v", v)
	}
	other := everydayInput(usd(100_00), usd(200_00))
	other.HouseholdMethod = MethodEnvelope
	if v, ok := other.EverydayBudget(); ok {
		t.Errorf("another method has the budget %+v", v)
	}
	budgets := []domain.Budget{{ID: "a"}}
	if OneByOne(budgets, MethodFlex) != nil || len(OneByOne(budgets, MethodZeroBased)) != 1 {
		t.Error("the budgets of the old method hold in the flex method, or not in their own")
	}
}

// Going over the everyday amount is told once, and the budgets of the other methods are not looked at.
func TestNewlyOverInTheFlexMethod(t *testing.T) {
	usd := func(cents int64) money.Money { return money.New(cents, "USD") }
	food := []domain.Budget{{ID: "b", CategoryID: "food", OwnerID: domain.GroupOwnerID, Period: domain.PeriodMonthly, Limit: usd(10_00)}}
	below, over := everydayInput(usd(150_00), usd(100_00)), everydayInput(usd(150_00), usd(200_00))
	for name, c := range map[string]struct {
		then, now ViewInput
		want      []string
	}{
		"goes over":   {below, over, []string{EverydayID}},
		"stays over":  {over, over, nil},
		"stays below": {below, below, nil},
	} {
		if got := NewlyOver(food, c.then, food, c.now); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
