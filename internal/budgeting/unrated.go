// SPDX-License-Identifier: MIT

package budgeting

import (
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// Unrated names the currencies without an exchange rate, sorted, that keep a budget from having figures: its own,
// and those of what it counts in the period that v is about, by its own rule for categories, tags, parts and people.
// A budget that carries over also needs what came before. It is the one answer for every page.
func (in ViewInput) Unrated(v ViewBudget) []string {
	from := v.Start
	if in.Carries(v.Budget) {
		from, _ = carriedSince(v.Budget, v.Start, in.Period)
	}
	return in.UnratedBetween(v, from, CountedUntil(v.Start, v.End, dateutil.WallClockUTC(in.Period.Now)))
}

// Lacking names the currencies without an exchange rate, sorted, that keep the budgets of the period from
// having figures. In the flex method those are the ones of the everyday amount. A budget that begins only
// from until on is left out.
func (in ViewInput) Lacking(budgets []domain.Budget, until time.Time) []string {
	if in.HouseholdMethod == MethodFlex {
		everyday, _ := in.EverydayBudget()
		return everyday.NoRate
	}
	var codes []string
	for _, budget := range OneByOne(budgets, in.HouseholdMethod) {
		own, begun := in, false
		if own.Period, begun = in.Period.For(budget, until); !begun {
			continue
		}
		if view := EvaluateViewBudget(budget, own); view.Error != nil {
			codes = append(codes, own.Unrated(view)...)
		}
	}
	slices.Sort(codes)
	return slices.Compact(codes)
}

// UnratedLeftover is Unrated for the periods whose leftover goes into the pool of the month in view, see
// ViewBudget.PooledRollover.
func (in ViewInput) UnratedLeftover(v ViewBudget) []string {
	p, month := in.Period, dateutil.MonthStart(dateutil.DayStart(in.Period.Anchor))
	from, _ := PeriodRangeAnchored(v.Budget.Period, dateutil.AddMonths(month, -1), p.WeekStart, p.PayCycleAnchor)
	if in.Carries(v.Budget) {
		from, _ = carriedSince(v.Budget, from, p)
	}
	return in.UnratedBetween(v, from, month)
}

// UnratedBetween is Unrated for the days from one to before another.
func (in ViewInput) UnratedBetween(v ViewBudget, from, until time.Time) []string {
	b, codes := v.Budget.WithBaseCurrency(in.Base), map[string]bool{}
	add := func(code string) {
		if !in.Rates.Has(code) {
			codes[code] = true
		}
	}
	add(b.Limit.Currency)
	all := NettedLedger(in.Transactions)
	if in.Ledger != nil {
		all = *in.Ledger
	}
	var unrated NettedLedger
	for i := range all {
		if t := &all[i]; !in.Rates.Has(t.Amount.Currency) && dateutil.InRange(t.Date, from, until) && ActiveOn(b, t.Date) {
			unrated = append(unrated, *t)
		}
	}
	for _, t := range WithAccountOwners(unrated, in.Accounts) {
		// An amount that cannot be added up is not a question of rates.
		if _, counts, err := ContributionChecked(b, t, func(id string) bool { return v.Covers[id] }); err == nil && counts {
			add(t.Amount.Currency)
		}
	}
	errs := make([]error, 0, len(v.Issues)+1)
	if v.Error != nil {
		errs = append(errs, v.Error)
	}
	for _, issue := range v.Issues {
		errs = append(errs, issue.Err)
	}
	for _, err := range errs {
		if noRate := (*NoRateError)(nil); errors.As(err, &noRate) {
			add(noRate.Currency)
		}
	}
	if len(codes) == 0 && slices.ContainsFunc(errs, isRateErr) { // a bill that nobody paid yet
		for _, bill := range in.Recurring {
			if bill.Active() && (b.TracksCategory(bill.CategoryID) || v.Covers[bill.CategoryID]) {
				add(bill.Amount.Currency)
			}
		}
	}
	return slices.Sorted(maps.Keys(codes))
}

// carriedSince returns the first day of the first period from which a budget that carries over has something in the
// period that begins on current. When nobody recorded it, that is the period before, and assumed is true.
func carriedSince(b domain.Budget, current time.Time, p ViewPeriod) (first time.Time, assumed bool) {
	first, assumed = b.RolloverStart, b.RolloverStart.IsZero()
	if assumed {
		first, _ = PreviousPeriodRangeAnchored(b.Period, current, p.WeekStart, p.PayCycleAnchor)
	}
	first, _ = PeriodRangeAnchored(b.Period, first, p.WeekStart, p.PayCycleAnchor)
	if first.After(current) {
		first = current
	}
	return first, assumed
}
