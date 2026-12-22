// SPDX-License-Identifier: MIT

package budgets

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/settings"
	"github.com/monstercameron/CashFlux/internal/smoothing"
)

// picture is what the page shows, worked out from one snapshot of the records.
type picture struct {
	calendar
	// from is the first day in view, to the day after the last, which is how the packages behind
	// this one bound a period.
	from, to  time.Time
	member    string
	prefs     prefs.Prefs
	household settings.Settings
	figures   budgeting.ViewInput
	// unratedBills are kept out of figures, so that one bill without an exchange rate does not take
	// the others with it.
	unratedBills []domain.Recurring
	views        []budgeting.ViewBudget
}

func (s service) Page(ctx context.Context, view View) (Page, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Page, error) {
		p, err := s.picture(r, view)
		if err != nil {
			return Page{}, err
		}
		page := Page{From: p.from, To: lastDay(p.to), Base: p.base, Method: Method(p.method()), Phase: p.phase()}
		for _, v := range p.views {
			page.Budgets = append(page.Budgets, p.line(v))
		}
		sortLines(page.Budgets)
		return page, p.totals(r, &page)
	})
}

// picture loads the records and works out the budgets that were part of the plan during a view.
func (s service) picture(r kernel.Reader, view View) (picture, error) {
	in, err := s.view(r, time.Time{})
	if err != nil {
		return picture{}, err
	}
	p := picture{calendar: in, from: dateutil.DayStart(view.From), to: dateutil.DayStart(view.To).AddDate(0, 0, 1), member: view.MemberID}
	if view.From.IsZero() || !p.to.After(p.from) {
		p.from, p.to = budgeting.PeriodRange(domain.PeriodMonthly, in.day, in.weekStart)
	}
	p.day = budgeting.ResolveViewPeriod(p.from, p.to, in.now, in.weekStart, in.payday).Anchor
	raw, _, err := kernel.Value(r, kernel.SettingValues, prefs.StorageKey)
	if err != nil {
		return picture{}, err
	}
	if p.prefs, err = prefs.Parse(raw); err != nil {
		return picture{}, err
	}
	if p.household, err = kernel.Settings(r); err != nil {
		return picture{}, err
	}
	if p.figures, err = p.calendar.figures(r); err != nil {
		return picture{}, err
	}
	p.figures.ShowPrior = true
	p.figures.Recurring, p.unratedBills = split(p.figures.Recurring, func(bill domain.Recurring) bool { return p.rated(bill.Amount.Currency) })
	all, err := kernel.List(r, kernel.Budgets)
	if err != nil {
		return picture{}, err
	}
	for _, b := range budgeting.ViewBudgets(all, view.MemberID) {
		if b.EffectiveFrom.IsZero() || !p.from.Before(dateutil.DayStart(b.EffectiveFrom)) {
			p.views = append(p.views, budgeting.EvaluateViewBudget(b, p.figures))
		}
	}
	return p, nil
}

// lastDay returns the last day of a period that ends before a day.
func lastDay(before time.Time) time.Time { return before.AddDate(0, 0, -1) }

// split separates what passes a test from what does not.
func split[T any](all []T, test func(T) bool) (passed, failed []T) {
	for _, v := range all {
		if test(v) {
			passed = append(passed, v)
		} else {
			failed = append(failed, v)
		}
	}
	return passed, failed
}

func (p picture) phase() Phase {
	today := dateutil.DayStart(p.now)
	switch {
	case !today.Before(p.to):
		return Past
	case today.Before(p.from):
		return Future
	}
	return Current
}

func (p picture) method() budgeting.Methodology {
	return budgeting.ParseMethodology(p.household.BudgetMethodology)
}

func (p picture) methodOf(b domain.Budget) budgeting.Methodology {
	if own := budgeting.Methodology(b.Methodology); b.Methodology != "" && own.Valid() {
		return own
	}
	return p.method()
}

// rated reports whether amounts in a currency can be converted.
func (c calendar) rated(code string) bool {
	_, err := c.rates.Convert(money.New(1, code), c.base)
	return !errors.Is(err, currency.ErrUnknownRate) && !errors.Is(err, currency.ErrInvalidRate)
}

// missing returns the currencies without an exchange rate, sorted and without repeats.
func (c calendar) missing(codes []string) []string {
	_, missing := split(codes, c.rated)
	slices.Sort(missing)
	return slices.Compact(missing)
}

var states = map[budgeting.State]State{
	budgeting.StateOK: OnTrack, budgeting.StateNear: Near, budgeting.StateOver: Over, budgeting.StateUnavailable: Unavailable,
}

func (p picture) line(v budgeting.ViewBudget) Line {
	b, st := v.Budget, v.Status
	line := Line{
		ID: b.ID, Name: b.Name, OwnerID: b.OwnerID, CategoryIDs: b.TrackedCategoryIDs(), Tags: b.TrackedTags,
		Period: Period(b.Period), From: v.Start, To: lastDay(v.End), Saving: b.IsSaving(), Method: Method(p.methodOf(b)),
		State: Unavailable, JustStarted: v.Early, Covered: v.Covered, CarryStartAssumed: v.Rollover.StartAssumed,
	}
	if !v.Valid {
		line.Missing = p.unratedIn(v)
		return line
	}
	none := money.Zero(st.Limit.Currency)
	line.State, line.Percent = states[st.State], st.Percent
	line.Base, line.Raised = st.Base, money.New(v.Boost, none.Currency)
	line.Limit, line.Spent, line.Left = st.Limit, st.Spent, st.Remaining
	line.CarriedIn, line.ProjectedOver = none, none
	if v.HasCarry {
		line.CarriedIn = v.Carry
	}
	if v.PaceOver.IsPositive() {
		line.ProjectedOver = v.PaceOver
	}
	line.PerDay = money.New(v.RestPerDay, none.Currency)
	line.BillsDue, line.Free = kernel.Total{Amount: none}, st.Remaining
	if !b.IsSaving() && v.CommitmentError == nil {
		line.BillsDue.Amount, line.Free = v.Committed.Required, v.FreeAfterCommitted
		for _, bill := range v.Committed.Items {
			line.Bills = append(line.Bills, Bill{RecurringID: bill.RecurringID, Name: bill.Label, Amount: bill.Amount, SetAside: bill.Smoothed})
		}
	}
	p.addUnratedBills(&line, v)
	if v.HasPrior {
		line.Previous = &Previous{Limit: v.Prior.Limit, Spent: v.Prior.Spent}
	}
	if p.methodOf(b) == budgeting.MethodEnvelope {
		if available, err := budgeting.EnvelopeAvailableForView(b, p.figures, v.Covers); err == nil {
			line.Envelope = &available
		} else {
			line.Missing = p.unratedIn(v)
		}
	}
	return line
}

// addUnratedBills names the bills that cannot be added up, in their own currency.
func (p picture) addUnratedBills(line *Line, v budgeting.ViewBudget) {
	if v.Budget.IsSaving() {
		return
	}
	var codes []string
	for _, bill := range p.unratedBills {
		if !bill.Active() || !bill.Amount.IsNegative() || !v.Covers[bill.CategoryID] {
			continue
		}
		amount := bill.Amount.Abs()
		if bill.Smooths() {
			part, err := smoothing.SetAside(amount, bill.Cadence, v.Start, v.End)
			if err == nil {
				amount = part
			} // else more than an amount can hold: the whole bill is named, and the total stays incomplete
		} else if len(smoothing.OccurrencesIn(bill, v.Start, v.End)) == 0 {
			continue
		}
		line.Bills = append(line.Bills, Bill{RecurringID: bill.ID, Name: bill.Label, Amount: amount, SetAside: bill.Smooths()})
		codes = append(codes, bill.Amount.Currency)
	}
	line.BillsDue.Missing = p.missing(codes)
}

// unratedIn lists the currencies without a rate among a budget's amount and what it counts.
func (p picture) unratedIn(v budgeting.ViewBudget) []string {
	codes := []string{v.Budget.Limit.Currency}
	for _, t := range *p.figures.Ledger {
		if counts(v, t) {
			codes = append(codes, t.Amount.Currency)
		}
	}
	return p.missing(codes)
}

// counts reports whether a budget may count a transaction, whatever its day.
func counts(v budgeting.ViewBudget, t domain.Transaction) bool {
	return v.Budget.TracksAnyTag(t.Tags) || v.Covers[t.CategoryID] ||
		slices.ContainsFunc(t.Splits, func(part domain.CategorySplit) bool { return v.Covers[part.CategoryID] })
}

// sortLines puts what needs attention first, then what is used up most.
func sortLines(lines []Line) {
	rank := func(l Line) int {
		switch {
		case l.State == Over:
			return 0
		case l.State == Near, l.ProjectedOver.IsPositive():
			return 1
		}
		return 2
	}
	slices.SortStableFunc(lines, func(a, b Line) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(b.Percent, a.Percent), cmp.Compare(a.Name, b.Name))
	})
}
