// SPDX-License-Identifier: MIT

package budgeting

import (
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// RatedRecurring splits bills into those whose currencies (current and historical) convert with
// rates and those that do not. Budgets and Home both evaluate individual budgets against rated
// bills only so an unrated bill never hides a budget's standing or pace.
func RatedRecurring(all []domain.Recurring, rates currency.Rates) (rated, unrated []domain.Recurring) {
	for _, bill := range all {
		ok := true
		for _, v := range bill.Versions() {
			if _, err := rates.Convert(money.New(1, v.Amount.Currency), rates.Base); currency.NoRate(err) {
				ok = false
				break
			}
		}
		if ok {
			rated = append(rated, bill)
		} else {
			unrated = append(unrated, bill)
		}
	}
	return rated, unrated
}

// Unrated names the currencies without an exchange rate, sorted, that keep a budget from having figures: its own,
// and those of what it counts in the period that v is about, by its own rule for categories, tags, parts and people.
// A budget that carries over also needs what came before. It is the one answer for every page.
func (in ViewInput) Unrated(v ViewBudget) []string {
	from := v.Start
	if in.CarriesOn(v.Budget, v.Start) {
		from, _ = CarriedSince(v.Budget, v.Start, in.Period)
	}
	return in.UnratedBetween(v, from, CountedUntil(from, v.End, dateutil.WallClockUTC(in.Period.Now)))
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
	_, periodActive := ActiveRange(b, v.Start, v.End)
	if v.Start.IsZero() || v.End.IsZero() {
		// Callers such as the year grid pass an explicit [from, until) window without period bounds.
		_, periodActive = ActiveRange(b, from, until)
	}
	startDay := dateutil.CalendarDayUTC(v.Start)
	var effDay time.Time
	if !b.EffectiveFrom.IsZero() {
		effDay = dateutil.CalendarDayUTC(b.EffectiveFrom)
	}
	var unrated NettedLedger
	for i := range all {
		t := &all[i]
		if in.Rates.Has(t.Amount.Currency) || !dateutil.InRange(t.Date, from, until) {
			continue
		}
		// Match rollover_view (EndedOn applies to carried prior periods) and viewDays
		// (an evaluated period starting before EndedOn still counts days through until).
		if dateutil.CalendarDayUTC(t.Date).Before(startDay) {
			if !ActiveOn(b, t.Date) {
				continue
			}
		} else if !periodActive || (!effDay.IsZero() && dateutil.CalendarDayUTC(t.Date).Before(effDay)) {
			continue
		}
		unrated = append(unrated, *t)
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
	if len(codes) == 0 && slices.ContainsFunc(errs, currency.NoRate) { // a bill that nobody paid yet
		for _, bill := range in.Recurring {
			if (bill.Active() && CountsBill(b, bill, in.Accounts, v.Covers)) || (bill.EverSpread() && CountsBillEver(b, bill, in.Accounts, v.Covers)) {
				for _, ver := range bill.Versions() {
					add(ver.Amount.Currency)
				}
			}
		}
	}
	return slices.Sorted(maps.Keys(codes))
}
