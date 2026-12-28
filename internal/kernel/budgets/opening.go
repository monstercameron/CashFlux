// SPDX-License-Identifier: MIT

package budgets

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/prefs"
)

// Case is the sentence the page opens with.
type Case string

// The sentences, with what they say. Amounts that are not named here are zero.
const (
	// NoBudgets: there is nothing to say yet.
	NoBudgets Case = "none"
	// AllFine: Left is what the budgets still allow until the last day in view.
	AllFine Case = "fine"
	// OneOver: Budget is over by Amount, the others have Left.
	OneOver Case = "over"
	// ManyOver: Count budgets are over by Amount together, the others have Left.
	ManyOver Case = "over-many"
	// NothingLeft: the budgets allow nothing more until the last day in view.
	NothingLeft Case = "spent"
	// OnlySaving: there are only budgets that save up; Amount is put aside of Of.
	OnlySaving Case = "saving"
	// PastFine and PastOver: the days in view ended Amount inside or over the budgets.
	PastFine Case = "past-fine"
	PastOver Case = "past-over"
	// NextFits: the plan gives out Amount of the Of that is expected, NextOver: it gives out Amount
	// more, NextPlain: it comes to Amount and no income is known.
	NextFits  Case = "next-fits"
	NextOver  Case = "next-over"
	NextPlain Case = "next-plain"
	// FlexLeft and FlexOver: Amount is left for everyday spending, or it is over by that. FlexUnset:
	// no amount is set.
	FlexLeft  Case = "flex-left"
	FlexOver  Case = "flex-over"
	FlexUnset Case = "flex-none"
	// NoRates: no budget has figures for want of the exchange rates that Left names.
	NoRates Case = "unknown"
)

// IncomeKind says where the income a plan counts on comes from.
type IncomeKind string

// The kinds of income a plan can count on.
const (
	AllIncome   IncomeKind = "all"
	Paychecks   IncomeKind = "paychecks"
	IncomeFrom  IncomeKind = "categories"
	FixedIncome IncomeKind = "fixed"
)

// Opening is the answer at the top of the page. A total that misses an exchange rate names the
// currency. Page.Unassigned says how much of the income has no job yet, for zero-based budgets.
type Opening struct {
	Case             Case
	BudgetID, Budget string
	// Count is how many budgets the sentence is about.
	Count int
	// Basis is where Page.Income comes from, and Months the number of months it is the average of: those
	// that the records have as a whole, so there may be none yet. It is zero for an amount somebody set.
	Basis  IncomeKind
	Months int
	// Left is what the budgets that are not over still allow from today to the last day in view,
	// after the bills that are still to be paid: what is left of the running periods, and the plan
	// of those that begin in view. A period that runs past the view counts with its share of the
	// days.
	Amount, Left, Of kernel.Total
}

func (p picture) opening(r kernel.Reader, page *Page) error {
	out := &page.Opening
	if out.Basis, out.Months = incomeBasis(p.prefs); out.Months > 0 {
		_, _, out.Months = p.countsOn().Months(*p.figures.Ledger, p.incomeDay(page.Phase))
	}
	none := kernel.Total{Amount: money.Zero(p.base)}
	out.Amount, out.Left, out.Of = none, none, none
	if page.Pool != nil {
		p.openFlex(page)
		return nil
	}
	var unknown []string
	spending, known := 0, 0
	for _, line := range page.Budgets {
		if line.Standing == Unknown {
			unknown = append(unknown, line.Missing...)
			continue
		}
		known++
		if !line.Saving {
			spending++
		}
	}
	switch {
	case len(page.Budgets) == 0:
		out.Case = NoBudgets
		return nil
	case known == 0:
		out.Case, out.Left.Missing = NoRates, p.missing(unknown)
		return nil
	case spending == 0:
		return p.openSaving(r, page, unknown)
	case page.Phase == Future:
		return p.openNext(r, page)
	case page.Phase == Past:
		return p.openPast(r, page, unknown)
	}
	return p.openCurrent(r, page, unknown)
}

// incomeBasis says how the income the plan counts on is worked out, see picture.income.
func incomeBasis(p prefs.Prefs) (IncomeKind, int) {
	switch mode := p.BudgetIncomeMode; mode {
	case budgeting.IncomeModeFixed:
		return FixedIncome, 0
	case budgeting.IncomeModeAll, budgeting.IncomeModePaychecks, budgeting.IncomeModeCategories:
		return IncomeKind(mode), max(1, p.BudgetIncomeAvgMonths)
	}
	if p.MonthlyIncomeMinor > 0 {
		return FixedIncome, 0
	}
	return AllIncome, 1
}

func (p picture) openFlex(page *Page) {
	out, left := &page.Opening, page.Pool.Left
	out.Amount = kernel.Total{Amount: left.Abs(), Missing: page.Pool.Missing}
	switch {
	case !page.Pool.Target.IsPositive():
		out.Case, out.Amount.Amount = FlexUnset, money.Zero(p.base)
	case left.IsNegative():
		out.Case = FlexOver
	default:
		out.Case = FlexLeft
	}
}

func (p picture) openSaving(r kernel.Reader, page *Page, unknown []string) error {
	var saved, of []money.Money
	for _, line := range page.Budgets {
		if line.Standing == Unknown {
			unknown = append(unknown, line.Missing...)
			continue
		}
		saved, of = append(saved, line.Spent), append(of, line.Limit)
	}
	page.Opening.Case = OnlySaving
	var err error
	if page.Opening.Amount, err = p.sum(r, saved); err != nil {
		return err
	}
	if page.Opening.Of, err = p.sum(r, of); err != nil {
		return err
	}
	missing := p.missing(unknown)
	page.Opening.Amount.Missing = p.missing(append(page.Opening.Amount.Missing, missing...))
	page.Opening.Of.Missing = p.missing(append(page.Opening.Of.Missing, missing...))
	return nil
}

// openNext compares the plan of a period ahead with the income that is expected.
func (p picture) openNext(r kernel.Reader, page *Page) error {
	out := &page.Opening
	var err error
	if out.Amount, err = join(page.Planned, page.Saved); err != nil {
		return err
	}
	if out.Of, err = join(page.Income, page.CarriedIn); err != nil {
		return err
	}
	switch {
	case page.MemberID != "":
		out.Case, out.Of = NextPlain, kernel.Total{Amount: money.Zero(p.base)}
		out.Amount = page.Planned
	case !out.Amount.Complete() || !out.Of.Complete():
		missing := p.missing(slices.Concat(out.Amount.Missing, out.Of.Missing))
		out.Case, out.Amount, out.Of = NextPlain, page.Planned, kernel.Total{Amount: money.Zero(p.base), Missing: missing}
	case !out.Of.Amount.IsPositive():
		out.Case, out.Amount, out.Of = NextPlain, page.Planned, kernel.Total{Amount: money.Zero(p.base)}
	case out.Amount.Amount.Amount > out.Of.Amount.Amount:
		out.Case = NextOver
		out.Amount.Amount, err = out.Amount.Amount.Sub(out.Of.Amount)
	default:
		out.Case = NextFits
	}
	return err
}

// join adds two totals in the base currency.
func join(a, b kernel.Total) (kernel.Total, error) {
	sum, err := a.Amount.Add(b.Amount)
	missing := slices.Concat(a.Missing, b.Missing)
	slices.Sort(missing)
	return kernel.Total{Amount: sum, Missing: slices.Compact(missing)}, err
}

// openPast adds up what the periods that ended in view had left. When none did, as with a yearly
// budget, it is the share of the plan for those days less what is gone of them.
func (p picture) openPast(r kernel.Reader, page *Page, unknown []string) error {
	var left []money.Money
	for _, v := range p.views {
		if v.Budget.IsSaving() || v.Budget.TrackingOnly || !v.Valid {
			continue
		}
		carries := p.figures.Carries(v.Budget)
		var last budgeting.ViewBudget
		hasLast := false
		for ; !v.End.After(p.to); v = p.after(v) {
			if !v.Valid {
				unknown = append(unknown, p.figures.Unrated(v)...)
				hasLast = false
				break
			}
			if carries {
				last, hasLast = v, true
				continue
			}
			rem, err := budgeting.StatusLeft(v.Status)
			if err != nil {
				return err
			}
			left = append(left, rem)
		}
		if carries && hasLast {
			rem, err := budgeting.StatusLeft(last.Status)
			if err != nil {
				return err
			}
			left = append(left, rem)
		}
	}
	total, err := p.sum(r, left)
	if err != nil {
		return err
	}
	if len(left) == 0 {
		var gone money.Money
		if gone, err = p.goneInView(page.Spent.Amount); err == nil {
			total.Amount, err = page.Planned.Amount.Sub(gone)
		}
		if err != nil {
			return err
		}
		unknown = append(unknown, slices.Concat(page.Planned.Missing, page.Spent.Missing)...)
	}
	total.Missing = p.missing(append(unknown, total.Missing...))
	page.Opening.Case = PastFine
	if total.Amount.IsNegative() {
		page.Opening.Case = PastOver
	}
	total.Amount, err = total.Amount.AbsChecked()
	page.Opening.Amount = total
	return err
}

// goneInView adds to what was spent in the days in view what else is gone of the spending budgets in them.
func (p picture) goneInView(spent money.Money) (money.Money, error) {
	var plans []budgeting.Status
	for _, v := range p.views {
		if !v.Budget.IsSaving() && !v.Budget.TrackingOnly && v.Valid {
			plans = append(plans, budgeting.Status{Budget: v.Budget})
		}
	}
	bills, _ := split(p.figures.Recurring, func(bill domain.Recurring) bool { return p.rated(bill.Amount.Currency) })
	_, counted, booked := p.asOne(plans, money.Zero(p.base))
	also, err := budgeting.AlsoGoneTogether(p.spendingScopes(), bills, booked, counted, p.figures.Accounts, p.from, p.to, p.now, p.base, p.rates)
	if codes := noRateIn(err); codes != nil {
		return spent, nil // The budget that paid it has no figures, and its currency is named.
	}
	if err != nil {
		return money.Money{}, err
	}
	return spent.Add(also)
}

func (p picture) openCurrent(r kernel.Reader, page *Page, unknown []string) error {
	out := &page.Opening
	var left, over []money.Money
	var worst Line
	views := make(map[string]budgeting.ViewBudget, len(p.views))
	for _, v := range p.views {
		views[v.Budget.ID] = v
	}
	for _, line := range page.Budgets {
		switch {
		case line.Saving || line.TrackingOnly || line.Standing == Unknown:
		case line.Standing == OverLimit:
			if len(over) == 0 {
				worst = line
			}
			over = append(over, line.By)
		default:
			unknown = append(unknown, line.BillsDue.Missing...)
			allowed, missing, err := p.allowed(views[line.ID])
			if err != nil {
				return err
			}
			left, unknown = append(left, allowed...), append(unknown, missing...)
		}
	}
	var err error
	if out.Left, err = p.sum(r, left); err != nil {
		return err
	}
	out.Left.Missing = p.missing(append(unknown, out.Left.Missing...))
	switch out.Count = len(over); {
	case len(over) == 1:
		out.Case, out.BudgetID, out.Budget, out.Amount.Amount = OneOver, worst.ID, worst.Name, worst.By
	case len(over) > 1:
		out.Case = ManyOver
		out.Amount, err = p.sum(r, over)
	case out.Left.Amount.IsPositive():
		out.Case = AllFine
	default:
		out.Case = NothingLeft
	}
	return err
}

// after returns the budget in the period that follows.
func (p picture) after(v budgeting.ViewBudget) budgeting.ViewBudget {
	in := p.figures
	in.ShowPrior, in.Period.Anchor = false, v.End
	return budgeting.EvaluateViewBudget(v.Budget, in)
}

// allowed returns what a budget still allows from today to the last day in view, one amount for each
// of its periods, and the currencies that keep one from being worked out. The plan of a period that
// has not begun counts without what is carried into it, which is in the period before.
func (p picture) allowed(v budgeting.ViewBudget) (amounts []money.Money, missing []string, err error) {
	free := v.FreeAfterCommitted
	for {
		if !v.Valid {
			return amounts, append(missing, p.figures.Unrated(v)...), nil
		}
		part, err := p.shareInView(free, v.Start, v.End)
		if err != nil {
			return nil, nil, err
		}
		amounts = append(amounts, part)
		if !v.End.Before(p.to) {
			return amounts, missing, nil
		}
		if v = p.after(v); !v.Start.Before(p.to) {
			return amounts, missing, nil
		}
		if !v.Valid {
			continue
		}
		if v.CommitmentError != nil {
			return nil, nil, v.CommitmentError
		}
		if free, err = v.Status.Base.Add(money.New(v.Boost, v.Status.Base.Currency)); err != nil {
			return nil, nil, err
		}
		if !v.Budget.IsSaving() {
			if free, err = free.Sub(v.Committed.Required); err != nil {
				return nil, nil, err
			}
		}
	}
}

// shareInView returns the part of an amount for the days of a period, from today on, that are in view.
func (p picture) shareInView(amount money.Money, start, end time.Time) (money.Money, error) {
	if !end.After(p.to) {
		return amount, nil
	}
	if today := dateutil.DayStart(p.now); today.After(start) {
		start = today
	}
	return amount.MulDiv(int64(dateutil.DaysBetween(start, p.to)), int64(dateutil.DaysBetween(start, end)), money.RoundHalfAwayFromZero)
}
