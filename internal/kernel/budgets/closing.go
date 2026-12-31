// SPDX-License-Identifier: MIT

package budgets

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/goalbook"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/monthclose"
)

// Closing is what there is to decide at the end of a month.
type Closing struct {
	// Month is its first day and Next the first day of the month after.
	Month, Next time.Time
	// Ended reports that the month is over. Until then its figures can still change.
	Ended bool
	// Over are the budgets that are over, the worst first, and OverTotal their sum. CoverOffer finds the
	// money for them.
	Over      []BudgetAmount
	OverTotal kernel.Total
	// NetLeft is the exact signed net leftover of all budgets together, satisfying
	// Stays + Pooled + Goes + Added - Uncovered == NetLeft.
	NetLeft kernel.Total
	// Left is what all budgets together have left, as Page says it: what one spent too much is taken off,
	// and a purchase counts once, however many of them track it. It is max(0, NetLeft) for display.
	// Leftover says what can be done with it.
	Left kernel.Total
	// Stays is the part of Left in budgets that carry over, which keep it for their next period. It is
	// negative when they are over together: they start that much lower. Pooled enters the household's
	// shared overflow pool. Goes is the part for the income of the next month or for a goal, and Added
	// what is left only because the budgets were raised with money from nowhere: nobody has it, so it
	// goes nowhere. Uncovered is how much of Stays is not backed by Left because reset or pool budgets
	// overspent more than their peers left. Pooled, Goes, Added and Uncovered are never negative.
	Stays, Pooled, Goes, Added, Uncovered kernel.Total
	// Raises are the raises CopyRaises would repeat, by name: those of the last period of a budget that ended in the
	// month. A budget that has one in the period after it already is not among them.
	Raises []BudgetAmount
	// Received is what came in, and Income what the plan counted on.
	Received, Income kernel.Total
	// Moved is set when the leftover of this closed month went to a goal and later spending
	// lowered what was actually left below the moved amount. Nothing is moved back automatically.
	Moved *MovedLeftover
}

// MovedLeftover records the figures when a closed month's moved leftover exceeds what is left now.
type MovedLeftover struct {
	GoalID, GoalName       string
	Moved, SpentMore, Left money.Money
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
		end, err := p.monthEnd(r, month, next)
		if err != nil {
			return Closing{}, err
		}
		if err := out.fill(p, r, end); err != nil {
			return Closing{}, err
		}
		if out.Ended {
			if out.Moved, err = movedAfterClose(r, p, month, memberID, end); err != nil {
				return Closing{}, err
			}
		}
		if err := p.worstFirst(out.Over); err != nil {
			return Closing{}, err
		}
		budgets := make([]domain.Budget, len(p.views))
		for i, v := range p.views {
			budgets[i] = v.Budget
		}
		for id, amount := range monthclose.CopyBoosts(budgets, p.raisePeriods, nil) {
			b := budgets[slices.IndexFunc(budgets, func(b domain.Budget) bool { return b.ID == id })]
			out.Raises = append(out.Raises, BudgetAmount{ID: id, Name: b.Name, Amount: money.New(amount, b.WithBaseCurrency(p.base).Limit.Currency)})
		}
		slices.SortFunc(out.Raises, func(a, b BudgetAmount) int { return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID)) })
		return out, nil
	})
}

// fill sets what the budgets have too much or left at the end of the month.
func (c *Closing) fill(p picture, r kernel.Reader, end monthEnd) error {
	var over []money.Money
	for _, o := range end.ended {
		if !o.left.IsNegative() {
			continue
		}
		amount := o.left.Abs()
		over = append(over, amount)
		i := slices.IndexFunc(c.Over, func(b BudgetAmount) bool { return b.ID == o.budget.ID })
		if i < 0 {
			c.Over = append(c.Over, BudgetAmount{ID: o.budget.ID, Name: o.budget.Name, Amount: amount})
			continue
		}
		var err error
		if c.Over[i].Amount, err = c.Over[i].Amount.Add(amount); err != nil {
			return err
		}
	}
	var err error
	if c.OverTotal, err = p.sum(r, over); err != nil {
		return err
	}
	c.OverTotal.Missing = p.missing(append(c.OverTotal.Missing, end.left.Missing...))
	c.NetLeft, c.Left, c.Stays, c.Pooled, c.Goes, c.Added, c.Uncovered = end.left, end.left, end.stays, end.pooled, end.goes, end.added, end.uncovered
	c.Left.Amount = notBelowZero(c.Left.Amount)
	return nil
}

func notBelowZero(amount money.Money) money.Money {
	return money.New(max(amount.Amount, 0), amount.Currency)
}

// movedAfterClose reports when a closed month's leftover went to a goal and later spending left
// less than was moved. Only the budgets recorded as having given money are compared against the
// moved amount, falling back to end.goes when none are marked.
func movedAfterClose(r kernel.Reader, p picture, month time.Time, memberID string, end monthEnd) (*MovedLeftover, error) {
	id := leftoverContributionID(month, memberID)
	allGoals, err := goalbook.All(r, p.moment)
	if err != nil {
		return nil, err
	}
	var goal domain.Goal
	var moved, movedRecordedBase money.Money
	found := false
	for _, g := range allGoals {
		for _, c := range g.Contributions {
			if c.ID == id {
				goal, moved, movedRecordedBase, found = g, c.Amount, c.BaseAmount, true
				break
			}
		}
		if found {
			break
		}
	}
	if !found || !moved.IsPositive() {
		return nil, nil
	}
	var movedBase money.Money
	switch {
	case movedRecordedBase.IsPositive() && movedRecordedBase.Currency != "":
		movedBase = movedRecordedBase
	case moved.Currency == p.base:
		movedBase = moved
	default:
		// Legacy cross-currency move without a saved base amount: do not let a new rate look like spending.
		return nil, nil
	}
	var given []endedPart
	for _, o := range end.ended {
		mark, _, err := kernel.Value(r, kernel.Values, budgetMonthKey(month, o.budget.ID))
		if err != nil {
			return nil, err
		}
		if mark == leftoverMoved {
			given = append(given, o)
		}
	}
	if missing, err := missingMarkedBudget(r, month, given); err != nil || missing {
		return nil, err
	}
	nowLeft, ok, err := movedNowLeft(r, p, month, end, given, movedBase.Currency)
	if err != nil || !ok {
		return nil, err
	}
	if !nowLeft.IsNegative() && nowLeft.Amount >= movedBase.Amount {
		return nil, nil
	}
	more, err := movedBase.Sub(nowLeft)
	if err != nil || !more.IsPositive() {
		return nil, err
	}
	return &MovedLeftover{
		GoalID: goal.ID, GoalName: goal.Name,
		Moved: movedBase, SpentMore: more, Left: notBelowZero(nowLeft),
	}, nil
}

// missingMarkedBudget reports whether any budget recorded as having given leftover for month is no
// longer present (for example after RemoveWithHistory), so we never compare against unrelated budgets.
func missingMarkedBudget(r kernel.Reader, month time.Time, given []endedPart) (bool, error) {
	present := make(map[string]bool, len(given))
	for _, o := range given {
		present[budgetMonthKey(month, o.budget.ID)] = true
	}
	prefix := leftoverBudgetKey + month.Format("2006-01") + ":"
	names, err := kernel.Names(r, kernel.Values)
	if err != nil {
		return false, err
	}
	for _, name := range names {
		if !strings.HasPrefix(name, prefix) || present[name] {
			continue
		}
		if mark, _, err := kernel.Value(r, kernel.Values, name); err != nil {
			return false, err
		} else if mark == leftoverMoved {
			return true, nil
		}
	}
	return false, nil
}

// movedNowLeft returns what the budgets that gave still have left in currency, or ok=false when
// comparing would require an FX rate that was not saved at the time of the move.
func movedNowLeft(r kernel.Reader, p picture, month time.Time, end monthEnd, given []endedPart, cur string) (money.Money, bool, error) {
	if len(given) == 0 {
		if cur != p.base || !end.goes.Complete() {
			return money.Money{}, false, nil
		}
		return end.goes.Amount, true, nil
	}
	if !sameMoveCurrency(p, given, cur) {
		return money.Money{}, false, nil
	}
	if cur != p.base {
		total := money.Zero(cur)
		for _, o := range given {
			var err error
			if total, err = total.Add(o.left); err != nil {
				return money.Money{}, false, err
			}
		}
		return total, true, nil
	}
	if !end.goes.Complete() {
		return money.Money{}, false, nil
	}
	sub, err := p.leftTogether(r, given)
	if err != nil || !sub.Complete() {
		return money.Money{}, false, err
	}
	// Like canMove, cap at what all budgets hand on together so overspending in
	// another budget still lowers what was actually left to move.
	return money.New(min(sub.Amount.Amount, end.goes.Amount.Amount), p.base), true, nil
}

func sameMoveCurrency(p picture, given []endedPart, cur string) bool {
	budgets := make([]domain.Budget, len(given))
	for i, o := range given {
		if o.left.Currency != cur || o.budget.WithBaseCurrency(p.base).Limit.Currency != cur {
			return false
		}
		budgets[i] = o.budget
	}
	seen := budgeting.CoverageOf(budgets, p.figures.Categories)
	for _, t := range p.figures.Transactions {
		if (!t.IsExpense() && !t.IsMoneyBack()) || !t.CountsInReports() {
			continue
		}
		inSpan := false
		for _, o := range given {
			if dateutil.InRange(t.Date, o.start, o.end) {
				inSpan = true
				break
			}
		}
		if inSpan && t.Amount.Currency != cur && seen.Counts(t, nil) {
			return false
		}
	}
	return true
}

// raisePeriods returns the starts of the last period of a budget that ended in the month, and of the one after it. They are zero
// when none did.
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
