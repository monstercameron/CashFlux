// SPDX-License-Identifier: MIT

package planning

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/cashflow"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/money"
)

// worthPace is the usual month for net worth, which a payment to a debt does not change. It is nil
// without one.
func worthPace(b saving.Book) (*Pace, error) {
	if !b.Month.Known() {
		return nil, nil
	}
	kept, err := b.Month.Income.Sub(b.Month.Spending)
	if err != nil {
		return nil, err
	}
	out := &Pace{Before: kept, Kept: kept, Income: b.Month.Income, Missing: b.Month.Missing}
	for _, flow := range b.Month.Flows {
		left, err := flow.Income.Sub(flow.Spending)
		if err != nil {
			return nil, err
		}
		out.Months = append(out.Months, DayAmount{Day: flow.To, Amount: left})
	}
	goals, missing, err := goalsAsk(b, 1)
	if err != nil {
		return nil, err
	}
	out.Missing = together(out.Missing, missing)
	if len(goals) > 0 {
		amount := money.New(goals[0], b.Rates.Base)
		out.Goals = &amount
	}
	return out, nil
}

// cashPace is the usual month for what can be spent: the same, less what debts take beyond what
// payoff goals already ask for (#852).
func cashPace(b saving.Book) (*Pace, error) {
	out, err := worthPace(b)
	if err != nil || out == nil {
		return out, err
	}
	debts, err := b.Month.Cost.Sub(b.Month.Spending)
	if err != nil {
		return nil, err
	}
	overlap, err := b.DebtGoalOverlap()
	if err != nil {
		return nil, err
	}
	if debts, err = debts.Sub(overlap); err != nil || debts.IsZero() {
		return out, err
	}
	out.Debts = &debts
	out.Kept, err = out.Before.Sub(debts)
	return out, err
}

// goalsAsk returns what the goals ask for together in each of some months after this one, in the household's
// currency, as Budgets has it for those months (goalplan.Ahead). What they still need this month is taken off
// what is free already.
func goalsAsk(b saving.Book, months int) (asked []int64, missing []string, err error) {
	ahead, err := goalplan.Ahead(b.Goals, b.Rates, b.Today, months+1)
	if err != nil {
		return nil, nil, err
	}
	asked = make([]int64, months)
	last := 0
	for _, g := range b.Goals {
		if !g.Known() && !g.Archived {
			missing = append(missing, g.Missing...)
		}
		for month, amount := range ahead[g.ID] {
			if month == 0 || amount == 0 {
				continue
			}
			inBase, err := b.Rates.Convert(money.New(amount, g.TargetAmount.Currency), b.Rates.Base)
			if err == nil {
				asked[month-1], err = money.Add(asked[month-1], inBase.Amount)
			}
			if err != nil {
				return nil, nil, err
			}
			last = max(last, month)
		}
	}
	return asked[:last], missing, nil
}

// ready is the first day on which there is a usual month: the one after the first whole month with
// records. Without records that is the month that begins next, or today's when it is the first.
func ready(b saving.Book) time.Time {
	first, ok := cashflow.FirstWholeMonth(b.Transactions)
	if !ok {
		first = dateutil.MonthStart(b.Today)
		if b.Today.Day() > 1 {
			first = dateutil.AddMonths(first, 1)
		}
	}
	return dateutil.AddMonths(first, 1)
}
