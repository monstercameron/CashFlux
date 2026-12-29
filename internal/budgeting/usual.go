// SPDX-License-Identifier: MIT

package budgeting

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/cashflow"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

const (
	// usualPeriods is how many complete periods the usual amount looks back.
	usualPeriods = 6
	// spikePeriods is how many of them it takes to tell a spike from the rule.
	spikePeriods = 3
)

// UsualSpend returns what a budget counts in one of its own periods as a rule: the average of the
// last six complete periods, from the first one with spending on. A period counts only when the records
// have all of it. The periods are those of the rhythm that the budget has now. From three of them on the highest is left out, so that a holiday or a repair does not
// raise the rest of the year. It is zero when nothing was spent or no whole period is on record, and an
// error when an exchange rate is missing. in.Now picks the period that is not complete yet.
// It looks at complete periods before now, so nothing that is dated after today is in it.
func UsualSpend(budget domain.Budget, all NettedLedger, in QuickFillInput) (money.Money, error) {
	budget = WithRhythmOf(budget, in.Now)
	limit := normalizedLimit(budget, in.Rates)
	var spends []int64
	began, aside := 0, int64(0)
	commitBudget := budget
	commitBudget.CategoryIDs = ScopeOf(budget, in.Covers).CategoryIDs
	first, _ := cashflow.FirstDay(all)
	end, _ := RangeOn(budget, in.Now, in.WeekStart, in.PayAnchor)
	known := in.known()
	known.Earlier = EarlierIn(all)
	// Every period below looks only at its own days, and a household can have ten years on record.
	from := end
	for range usualPeriods {
		from, _ = RangeOn(budget, from.AddDate(0, 0, -1), in.WeekStart, in.PayAnchor)
	}
	recent := NettedLedger(transactionsInPeriod(all, from, end))
	for range usualPeriods {
		start, _ := RangeOn(budget, end.AddDate(0, 0, -1), in.WeekStart, in.PayAnchor)
		if !cashflow.HasWhole(start, first) {
			break
		}
		spent, err := SpentRollup(budget, recent, start, end, in.Rates, in.Covers)
		if err != nil {
			return money.Money{}, err
		}
		posted := transactionsInPeriod(recent, start, end)
		also, err := AlsoGone(commitBudget, in.Recurring, posted, known, start, end, in.Now, limit.Currency, in.Rates)
		if err != nil {
			return money.Money{}, err
		}
		total, err := spent.Add(also)
		if err != nil {
			return money.Money{}, err
		}
		if len(spends) == 0 && !budget.IsSaving() {
			later, err := SetAsideForLater(commitBudget, in.Recurring, in.Accounts, start, end, limit.Currency, in.Rates)
			if err != nil {
				return money.Money{}, err
			}
			aside = later.Amount
		}
		spends, end = append(spends, max(0, total.Amount)), start
		if spent.IsPositive() || total.Amount > aside {
			began = len(spends)
		}
	}
	// A bill that is spread over months has its part of every period, also of those before the first spending.
	if spends = spends[:began]; began == 0 && aside > 0 {
		spends = []int64{aside}
	}
	usual, err := usualOf(spends)
	return money.New(usual, limit.Currency), err
}

// usualOf is the average of amounts, without the highest one when there are enough of them. See
// CashFlux.Budgets.usual in formal/lean.
func usualOf(amounts []int64) (int64, error) {
	if len(amounts) == 0 {
		return 0, nil
	}
	total, count := int64(0), len(amounts)
	for _, amount := range amounts {
		var err error
		if total, err = money.Add(total, amount); err != nil {
			return 0, err
		}
	}
	if count >= spikePeriods {
		total, count = total-slices.Max(amounts), count-1
	}
	return average(total, count)
}

// Rest is what is left of what a plan may give out once its other amounts have theirs: never less than
// nothing. See CashFlux.Budgets.rest in formal/lean.
func Rest(may, others int64) (int64, error) {
	left, err := money.Sub(may, others)
	return max(0, left), err
}

// FitRest shares what a plan may still give out between its amounts, in proportion and to the last
// unit. free is what it may give out, and used the part that is gone already. Nobody gets more than
// their amount, so a plan only shrinks. See CashFlux.Budgets.fit in formal/lean.
func FitRest(free, used int64, amounts []int64) ([]int64, error) {
	var total int64
	for _, amount := range amounts {
		var err error
		if total, err = money.Add(total, amount); err != nil {
			return nil, err
		}
	}
	if total == 0 {
		return make([]int64, len(amounts)), nil
	}
	return money.Allocate(max(0, min(free-used, total)), amounts)
}
