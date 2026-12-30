// SPDX-License-Identifier: MIT

package budgeting

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// EverydayID stands for the everyday amount of the flex method where a budget is named by its id. It has no
// name of its own: whoever shows it says "Everyday spending" in the language of the person.
const EverydayID = "everyday"

// OneByOne returns the budgets that hold one by one. In the flex method there are none: the everyday amount is
// the budget, see ViewInput.EverydayBudget, and the others count again after a change of the method.
func OneByOne(budgets []domain.Budget, method Methodology) []domain.Budget {
	if method == MethodFlex {
		return nil
	}
	return budgets
}

// InForce counts the budgets that hold on a day. budgets is how many there are; in the flex method the everyday
// amount is the only one, once it is set.
func InForce(budgets int, method Methodology, everyday FlexPlan, day time.Time) int {
	switch {
	case method != MethodFlex:
		return budgets
	case everyday.In(day).IsPositive():
		return 1
	}
	return 0
}

// EverydayBudget returns the everyday amount of the flex method as a budget of the month that the view looks
// at. ok is false in every other method, and for a month without an amount. Everything that asks how the
// budgets do asks here too, so that all pages say the same in the flex method. NoRate names the currencies
// that keep a part out of what was spent; an amount that cannot be converted leaves the view without figures.
func (in ViewInput) EverydayBudget() (v ViewBudget, ok bool) {
	if in.HouseholdMethod != MethodFlex {
		return ViewBudget{}, false
	}
	v = ViewBudget{Budget: domain.Budget{ID: EverydayID, Period: domain.PeriodMonthly, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared}}
	v.Start, v.End = PeriodRange(domain.PeriodMonthly, in.Period.Anchor, in.Period.WeekStart)
	target, err := in.Everyday.Over(v.Start, v.End, in.Everyday.In, in.Rates)
	if err != nil {
		if code := in.Everyday.In(v.Start).Currency; currency.NoRate(err) {
			v.NoRate = []string{code}
		}
		v.Budget.Limit = in.Everyday.In(v.Start)
		v.Status.Budget = v.Budget
		v.fail("read the everyday amount", err)
		return v, true
	}
	if !target.IsPositive() {
		return ViewBudget{}, false
	}
	v.Budget.Limit = target
	v.Status.Budget = v.Budget
	ledger := NettedLedger(in.Transactions)
	if in.Ledger != nil {
		ledger = *in.Ledger
	}
	until := CountedUntil(v.Start, v.End, in.Period.Now)
	noRate := noRates{}
	spent, err := flexPoolSpending(indexFlexCategories(in.Categories), ledger, in.Rates, v.Start, until, noRate)
	if err != nil {
		v.fail("add up everyday spending", err)
		return v, true
	}
	v.Status, err = EverydayStatus(spent, target)
	if err != nil {
		v.fail("add up everyday spending", err)
		return v, true
	}
	v.Status.Budget, v.Status.Start, v.Status.End = v.Budget, v.Start, v.End
	v.Valid, v.NoRate, v.FreeAfterCommitted = true, noRate[everydayPool], v.Status.Remaining
	return v, true
}

// EverydayStatus judges what was spent of an everyday amount, as every budget is judged.
func EverydayStatus(spent, target money.Money) (Status, error) {
	left, err := target.Sub(spent)
	return Status{
		Base: target, Limit: target, Spent: spent, Remaining: left, FreeAfterCommitted: left,
		Percent: PercentSpent(spent, target), State: classify(spent, target, DefaultNearThreshold),
	}, err
}
