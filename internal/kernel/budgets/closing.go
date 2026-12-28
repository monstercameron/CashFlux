// SPDX-License-Identifier: MIT

package budgets

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/monthclose"
)

// Closing is what there is to decide at the end of a month.
type Closing struct {
	// Month is its first day and Next the first day of the month after.
	Month, Next time.Time
	// Ended reports that the month is over. Until then its figures can still change.
	Ended bool
	// Over are the budgets that are over, the worst first, OverTotal their sum, and Left what the
	// others have left. CoverOffer finds the money for the first, Leftover says what can be done
	// with the second.
	Over      []BudgetAmount
	OverTotal kernel.Total
	Left      kernel.Total
	// Stays is the part of Left in budgets that carry over, which keep it for their next period. Goes is the
	// other part, for the income of the next month or for a goal.
	Stays, Goes kernel.Total
	// Raises are the raises CopyRaises would repeat, by name. A budget that has one in its next
	// period already is not among them.
	Raises []BudgetAmount
	// Received is what came in, and Income what the plan counted on.
	Received, Income kernel.Total
}

// BudgetAmount is a budget with an amount.
type BudgetAmount struct {
	ID, Name string
	Amount   money.Money
}

func (s service) Closing(ctx context.Context, day time.Time, memberID string) (Closing, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Closing, error) {
		if day.IsZero() {
			day = s.k.Now()
		}
		month := dateutil.MonthStart(dateutil.DayStart(day))
		next := dateutil.AddMonths(month, 1)
		p, err := s.picture(r, View{From: month, To: lastDay(next), MemberID: memberID})
		if err != nil {
			return Closing{}, err
		}
		page := Page{Phase: p.phase()}
		if err := p.income(r, &page); err != nil {
			return Closing{}, err
		}
		out := Closing{Month: month, Next: next, Ended: page.Phase == Past, Received: page.Received, Income: page.Income}
		var over, left []money.Money
		var unknown []string
		stays, goes := new(remainder), new(remainder)
		budgets := make([]domain.Budget, 0, len(p.views))
		for _, v := range p.views {
			budgets = append(budgets, v.Budget)
			if v.Budget.IsSaving() || v.Budget.TrackingOnly {
				continue
			}
			bOver, pOver, pLeft, pMissing, err := p.closeBudget(v, month, next)
			if err != nil {
				return Closing{}, err
			}
			if bOver.IsPositive() {
				out.Over = append(out.Over, BudgetAmount{ID: v.Budget.ID, Name: v.Budget.Name, Amount: bOver})
			}
			over, left, unknown = append(over, pOver...), append(left, pLeft...), append(unknown, pMissing...)
			part := goes
			if p.figures.Carries(v.Budget) {
				part = stays
			}
			part.left, part.unknown = append(part.left, pLeft...), append(part.unknown, pMissing...)
		}
		if out.OverTotal, err = p.sum(r, over); err != nil {
			return Closing{}, err
		}
		if out.Left, err = p.sum(r, left); err != nil {
			return Closing{}, err
		}
		if out.Stays, err = p.remaining(r, stays); err != nil {
			return Closing{}, err
		}
		if out.Goes, err = p.remaining(r, goes); err != nil {
			return Closing{}, err
		}
		missing := p.missing(unknown)
		out.OverTotal.Missing = p.missing(append(out.OverTotal.Missing, missing...))
		out.Left.Missing = p.missing(append(out.Left.Missing, missing...))
		if err := p.worstFirst(out.Over); err != nil {
			return Closing{}, err
		}
		for id, amount := range monthclose.CopyBoosts(budgets, p.raisePeriods, nil) {
			b := budgets[slices.IndexFunc(budgets, func(b domain.Budget) bool { return b.ID == id })]
			out.Raises = append(out.Raises, BudgetAmount{ID: id, Name: b.Name, Amount: money.New(amount, b.WithBaseCurrency(p.base).Limit.Currency)})
		}
		slices.SortFunc(out.Raises, func(a, b BudgetAmount) int { return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID)) })
		return out, nil
	})
}

// remainder is what some of the budgets have left, and the currencies without a rate that keep one of them out.
type remainder struct {
	left    []money.Money
	unknown []string
}

func (p picture) remaining(r kernel.Reader, part *remainder) (kernel.Total, error) {
	out, err := p.sum(r, part.left)
	out.Missing = p.missing(append(out.Missing, part.unknown...))
	return out, err
}

// closeBudget splits what each period of v.Budget that ended in the month truly left into overages and leftovers.
func (p picture) closeBudget(v budgeting.ViewBudget, month, next time.Time) (budgetOver money.Money, over, left []money.Money, unknown []string, err error) {
	ended, unknown, err := p.endedLeft(v, month, next)
	if err != nil {
		return money.Money{}, nil, nil, nil, err
	}
	for _, rem := range ended {
		if !rem.IsNegative() {
			left = append(left, rem)
			continue
		}
		amount := rem.Abs()
		if len(over) == 0 {
			budgetOver = amount
		} else if budgetOver, err = budgetOver.Add(amount); err != nil {
			return money.Money{}, nil, nil, nil, err
		}
		over = append(over, amount)
	}
	return budgetOver, over, left, unknown, nil
}

// endedLeft returns what each period of v.Budget that ended after one day and by another truly left, see
// budgeting.EndedIn, and the currencies that keep one from being worked out. For a budget that carries over (rollover
// or envelope), each period's limit already includes the prior period's ending balance, so only the last period
// counts instead of summing cumulative balances multiple times.
func (p picture) endedLeft(v budgeting.ViewBudget, after, until time.Time) (left []money.Money, unknown []string, err error) {
	carries := p.figures.Carries(v.Budget)
	for _, span := range budgeting.EndedIn(v.Budget, after, until, p.weekStart, p.payday) {
		if _, active := budgeting.ActiveRange(v.Budget, span.Start, span.End); !active {
			continue // The budget had not begun.
		}
		cur := v
		if !cur.Start.Equal(span.Start) {
			cur = p.at(v.Budget, span.Start)
		}
		if !cur.Valid {
			if carries {
				left = nil
			}
			return left, p.figures.Unrated(cur), nil
		}
		rem, err := budgeting.StatusLeft(cur.Status)
		if err != nil {
			return nil, nil, err
		}
		if carries {
			left = left[:0]
		}
		left = append(left, rem)
	}
	return left, nil, nil
}

// raisePeriods returns the starts of a budget's own period and of the one after it.
func (c calendar) raisePeriods(b domain.Budget) (from, to time.Time) {
	return monthclose.CarryTargetsAnchored(b, c.day, c.weekStart, c.payday)
}

// worstFirst sorts by what the amounts are worth in the base currency. They all have a rate.
func (c calendar) worstFirst(all []BudgetAmount) error {
	worth := make(map[string]int64, len(all))
	for _, b := range all {
		amount, err := c.rates.Convert(b.Amount, c.base)
		if err != nil {
			return err
		}
		worth[b.ID] = amount.Amount
	}
	slices.SortFunc(all, func(a, b BudgetAmount) int {
		return cmp.Or(cmp.Compare(worth[b.ID], worth[a.ID]), cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	return nil
}

// AdjustPreview is what AdjustAll would do.
type AdjustPreview struct {
	Changes []AmountChange
	// LeftOut names the budgets that keep their amount: there is nothing to take a percentage of, an
	// exchange rate is missing, or the change would leave less than nothing.
	LeftOut []string
	// Before and After add the amounts up; nil when the budgets differ in currency or in period.
	Before, After *money.Money
	// Stamps go into the Adjustment.
	Stamps map[string]kernel.Stamp
}

// AmountChange is a budget with its amount before and after a change.
type AmountChange struct {
	ID, Name      string
	Period        Period
	Before, After money.Money
}

func (s service) AdjustPreview(ctx context.Context, adjustment Adjustment) (AdjustPreview, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (AdjustPreview, error) {
		preview, _, err := s.adjusted(r, adjustment)
		if err != nil {
			return AdjustPreview{}, err
		}
		out := AdjustPreview{Stamps: make(map[string]kernel.Stamp, len(preview.Lines))}
		for _, line := range preview.Lines {
			b := line.Budget
			out.Changes = append(out.Changes, AmountChange{
				ID: b.ID, Name: b.Name, Period: Period(b.Period),
				Before: money.New(line.Before, b.Limit.Currency), After: money.New(line.After, b.Limit.Currency),
			})
			if out.Stamps[b.ID], err = kernel.StampOf(r, kernel.Budgets, b.ID); err != nil {
				return AdjustPreview{}, err
			}
		}
		slices.SortFunc(out.Changes, func(a, b AmountChange) int { return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID)) })
		for _, skip := range preview.Skipped {
			out.LeftOut = append(out.LeftOut, skip.Budget.Name)
		}
		slices.Sort(out.LeftOut)
		return out, out.addUp()
	})
}

func (a *AdjustPreview) addUp() error {
	first := a.Changes[0]
	before, after := money.Zero(first.Before.Currency), money.Zero(first.Before.Currency)
	for _, change := range a.Changes {
		if change.Period != first.Period || change.Before.Currency != first.Before.Currency {
			return nil
		}
		var err error
		if before, err = before.Add(change.Before); err != nil {
			return err
		}
		if after, err = after.Add(change.After); err != nil {
			return err
		}
	}
	a.Before, a.After = &before, &after
	return nil
}
