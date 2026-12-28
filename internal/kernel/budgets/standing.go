// SPDX-License-Identifier: MIT

package budgets

import (
	"cmp"
	"slices"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Standing is how a budget is doing, in the words of its row.
type Standing string

// The standings of a budget that is spent from. HeadingOver looks at the pace of spending;
// ShortForBills means that bills still to be paid need more than is left, and ForBills that they
// need all of it. UsedUp has nothing left, Ended is over, and Planned has not begun.
const (
	OverLimit     Standing = "over"
	ShortForBills Standing = "short-for-bills"
	HeadingOver   Standing = "heading-over"
	NearlyUsed    Standing = "near"
	Fine          Standing = "fine"
	UsedUp        Standing = "all-used"
	ForBills      Standing = "for-bills"
	Ended         Standing = "ended"
	Planned       Standing = "planned"
)

// The standings of a budget that saves up, which can be Planned as well.
const (
	StillSaving Standing = "saving"
	Reached     Standing = "reached"
	FellShort   Standing = "fell-short"
)

// Unknown is the standing of a budget without figures.
const Unknown Standing = "unknown"

// nearPercent is from when on all budgets together are NearlyUsed, as each of them is.
const nearPercent = int(budgeting.DefaultNearThreshold * 100)

// Group is the part of the list a budget belongs to.
type Group string

// The groups, in the order they are shown.
const (
	NeedsLook Group = "look"
	InOrder   Group = "track"
	SavingUp  Group = "saving"
	NoFigures Group = "unknown"
)

// Group returns the part of the list the budget belongs to.
func (l Line) Group() Group {
	switch {
	case l.Standing == Unknown:
		return NoFigures
	case l.Saving:
		return SavingUp
	case slices.Contains(needLook, l.Standing):
		return NeedsLook
	}
	return InOrder
}

// needLook are the standings that need a look, the worst first.
var needLook = []Standing{OverLimit, ShortForBills, HeadingOver, NearlyUsed}

// LeftAfterTransfer returns what remains of the budget after direct spending, bills already paid by outgoing
// transfer, and what a period that is over put aside for later bills. Saving budgets are unchanged.
func (l Line) LeftAfterTransfer() money.Money {
	if l.Saving {
		return l.Left
	}
	left, err := budgeting.StatusLeft(budgeting.Status{Remaining: l.Left, Committed: budgeting.CommittedResult{PaidByTransfer: l.PaidByTransfer, SetAside: l.SetAside}})
	if err != nil {
		return l.Left
	}
	return left
}

// Gone is what is gone of the budget: Spent, bills paid by outgoing transfer, and what a period that is over put
// aside for later bills. State and Percent judge it, so a bar and the words beside it show it too.
func (l Line) Gone() money.Money {
	if l.Saving || l.TrackingOnly {
		return l.Spent
	}
	return gone(l.Spent, l.PaidByTransfer, l.SetAside)
}

// Gone is what is gone of all budgets together, like Line.Gone.
func (w Whole) Gone() money.Money { return gone(w.Spent.Amount, w.PaidByTransfer) }

// LeftAfterTransfer is Left without the bills that were paid by outgoing transfer.
func (w Whole) LeftAfterTransfer() money.Money {
	if left, err := budgeting.PeriodLeft(w.Left.Amount, w.PaidByTransfer); err == nil {
		return left
	}
	return w.Left.Amount
}

// Over is by how much all budgets together are over, and zero while they are not. More can be gone than was allowed
// although no transaction says so yet: Standing knows the bills that were paid by transfer.
func (w Whole) Over() money.Money {
	left := w.LeftAfterTransfer()
	switch {
	case !left.IsNegative() && w.Standing != OverLimit:
		return money.Zero(left.Currency)
	case w.By.IsPositive():
		return w.By
	}
	return left.Abs()
}

// Spare reports that some of the income has no job yet and can still get one.
func (p Page) Spare() bool {
	return p.Pool == nil && p.Phase != Past && p.Unassigned != nil && p.Unassigned.IsPositive()
}

// EarnsNothing reports that a plan for all the income has no income to go by.
func (p Page) EarnsNothing() bool {
	return p.MemberID == "" && len(p.IncomeCategoriesGone) == 0 && p.Method == ZeroBased && p.Phase != Past &&
		p.Income.Complete() && !p.Income.Amount.IsPositive()
}

// PlanLeft is what the plan still allows, or nil when that is not what the answer is about or nothing is left.
func (p Page) PlanLeft() *money.Money {
	switch {
	case p.Whole != nil:
		if left := p.Whole.LeftAfterTransfer(); left.IsPositive() && p.Whole.Standing != OverLimit {
			return &left
		}
	case p.Opening.Case == AllFine:
		return &p.Opening.Left.Amount
	case p.Opening.Case == FlexLeft:
		return &p.Opening.Amount.Amount
	}
	return nil
}

// gone adds to what was spent what else is gone. A sum that cannot be held leaves that out, as
// budgeting.Status.Stands does.
func gone(spent money.Money, also ...money.Money) money.Money {
	sum := spent
	for _, amount := range also {
		if !amount.IsPositive() {
			continue
		}
		var err error
		if sum, err = sum.Add(amount); err != nil {
			return spent
		}
	}
	return sum
}

// stand works out the standing of a budget and where today is in its period.
func (p picture) stand(line *Line) {
	today := dateutil.DayStart(p.now)
	line.Days = dateutil.DaysBetween(line.From, line.To) + 1
	begun, ended := !today.Before(line.From), today.After(line.To)
	if begun && !ended {
		line.Day = dateutil.DaysBetween(line.From, today) + 1
		line.DaysLeft, line.Elapsed = line.Days-line.Day, line.Day*100/line.Days
	}
	if line.State == Unavailable {
		line.Standing = Unknown
		return
	}
	line.By = money.Zero(line.Left.Currency)
	trulyLeft := line.LeftAfterTransfer()
	open := trulyLeft.IsPositive()
	hasPaid := line.Gone().IsPositive()
	billsDue := line.BillsDue.Amount.IsPositive()
	switch {
	case line.Saving && !open && line.Spent.IsPositive():
		line.Standing = Reached
	case line.Saving && ended:
		line.Standing, line.By = FellShort, line.Left
	case line.Saving && begun:
		line.Standing, line.By = StillSaving, line.Left
	case trulyLeft.IsNegative() && !line.Saving:
		line.Standing, line.By = OverLimit, trulyLeft.Abs()
	case !begun:
		line.Standing = Planned
	case ended:
		line.Standing = Ended
	case line.TrackingOnly:
		line.Standing = Fine
	case line.Free.IsNegative() && billsDue:
		line.Standing, line.By = ShortForBills, line.Free.Abs()
	case line.ProjectedOver.IsPositive():
		line.Standing, line.By = HeadingOver, line.ProjectedOver
	case !open && hasPaid:
		line.Standing = UsedUp
	case open && line.Free.IsZero() && billsDue:
		line.Standing = ForBills
	case line.State == Near:
		line.Standing = NearlyUsed
	default:
		line.Standing = Fine
	}
}

// standPool judges the amount for everyday spending like a budget for the days in view.
func (p picture) standPool(pool *Pool) error {
	line := Line{From: p.from, To: lastDay(p.to), Limit: pool.Target, Spent: pool.Spent, Left: pool.Left, Free: pool.Left, State: Unavailable}
	if pool.Target.IsPositive() {
		status, err := budgeting.EverydayStatus(pool.Spent, pool.Target)
		if err != nil {
			return err
		}
		line.State, line.Percent = states[status.State], status.Percent
	}
	p.stand(&line)
	pool.Standing, pool.By, pool.Percent = line.Standing, line.By, line.Percent
	pool.Day, pool.Days, pool.DaysLeft, pool.Elapsed = line.Day, line.Days, line.DaysLeft, line.Elapsed
	return nil
}

// sortLines puts the groups in their order, what needs a look by how bad it is and the rest by name. How bad it is
// says the amount that is missing, and for a budget that is only nearly used up the part that is used.
func sortLines(lines []Line, rates currency.Rates) {
	groups := []Group{NeedsLook, InOrder, SavingUp, NoFigures}
	slices.SortStableFunc(lines, func(a, b Line) int {
		group := a.Group()
		order := cmp.Compare(slices.Index(groups, group), slices.Index(groups, b.Group()))
		if order == 0 && group == NeedsLook {
			order = cmp.Or(cmp.Compare(slices.Index(needLook, a.Standing), slices.Index(needLook, b.Standing)), rates.LargerFirst(a.By, b.By), cmp.Compare(b.Percent, a.Percent))
		}
		return cmp.Or(order, cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
}
