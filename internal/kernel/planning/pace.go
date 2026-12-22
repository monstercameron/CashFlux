// SPDX-License-Identifier: MIT

package planning

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/afford"
	"github.com/monstercameron/CashFlux/internal/cashflow"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/money"
)

// paceOf returns the usual month, or nil without one. spent says which of a month's costs count.
func paceOf(b saving.Book, spent func(cashflow.MonthFlow) money.Money, all money.Money) (*Pace, error) {
	if !b.Month.Known() {
		return nil, nil
	}
	kept, err := b.Month.Income.Sub(all)
	if err != nil {
		return nil, err
	}
	out := &Pace{Kept: kept, Income: b.Month.Income, Missing: b.Month.Missing}
	for _, flow := range b.Month.Flows {
		left, err := flow.Income.Sub(spent(flow))
		if err != nil {
			return nil, err
		}
		out.Months = append(out.Months, DayAmount{Day: flow.To, Amount: left})
	}
	goals, missing, err := goalsAsk(b)
	if err != nil {
		return nil, err
	}
	out.Missing = together(out.Missing, missing)
	var asked int64
	for _, g := range goals {
		if g.Wait == 0 {
			if asked, err = money.Add(asked, min(g.Each, g.Left)); err != nil {
				return nil, err
			}
		}
	}
	if asked > 0 {
		amount := money.New(asked, b.Rates.Base)
		out.Goals = &amount
	}
	return out, nil
}

// worthPace is the usual month for net worth, which a payment to a debt does not change.
func worthPace(b saving.Book) (*Pace, error) {
	return paceOf(b, func(m cashflow.MonthFlow) money.Money { return m.Spending }, b.Month.Spending)
}

// cashPace is the usual month for what can be spent.
func cashPace(b saving.Book) (*Pace, error) {
	return paceOf(b, func(m cashflow.MonthFlow) money.Money { return m.Cost }, b.Month.Cost)
}

// goalsAsk returns what the goals ask for in the months after this one, in the household's currency.
// What they still need this month is taken off what is free already.
func goalsAsk(b saving.Book) (out []afford.Goal, missing []string, err error) {
	for _, g := range b.Goals {
		if g.Archived || g.Reached() {
			continue
		}
		if !g.Known() {
			missing = append(missing, g.Missing...)
			continue
		}
		if g.Part == nil {
			continue
		}
		left, err := g.ToGo.Sub(g.Needs)
		if err != nil {
			return nil, nil, err
		}
		each, err := b.Value(*g.Part)
		if err != nil {
			return nil, nil, err
		}
		rest, err := b.Value(left)
		if err != nil {
			return nil, nil, err
		}
		if each == nil || rest == nil {
			missing = append(missing, g.TargetAmount.Currency)
			continue
		}
		asks := afford.Goal{Each: max(each.Amount, 0), Left: max(rest.Amount, 0)}
		if g.Paused {
			asks.Wait = max(monthsBetween(b.Today, g.PausedUntil)-1, 0)
		}
		out = append(out, asks)
	}
	return out, missing, nil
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
