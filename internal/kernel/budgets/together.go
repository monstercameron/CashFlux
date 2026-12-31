// SPDX-License-Identifier: MIT

package budgets

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/budgetview"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// part is a budget for some days that is looked at together with others.
type part struct {
	budget     domain.Budget
	covers     map[string]bool // all categories it counts
	start, end time.Time
}

// tracking returns the budget with all categories that it counts, as sums over bills need it.
func (o part) tracking() domain.Budget {
	b := o.budget
	b.CategoryIDs = budgeting.ScopeOf(b, o.covers).CategoryIDs
	return b
}

// partsInView returns the spending budgets that have figures, for the days in view.
func (p picture) partsInView() []part {
	var out []part
	for _, v := range p.views {
		if !v.Budget.IsSaving() && !v.Budget.TrackingOnly && v.Valid {
			out = append(out, part{budget: v.Budget, covers: v.Covers, start: p.from, end: p.to})
		}
	}
	return out
}

// goneTogether is what is gone of several budgets looked at as one, in the base currency. A purchase and a bill count
// once, however many of them track it. Every page that says what budgets have left together asks here: Budgets for the
// days in view, and the end of a month, see monthEnd.
func (p picture) goneTogether(parts []part) (money.Money, error) {
	spent, err := p.spentTogether(parts)
	if err != nil {
		return money.Money{}, err
	}
	for len(parts) > 0 {
		var same []part
		start, end := parts[0].start, parts[0].end
		same, parts = split(parts, func(o part) bool { return o.start.Equal(start) && o.end.Equal(end) })
		also, err := p.alsoGone(same, start, end)
		if err != nil {
			return money.Money{}, err
		}
		if spent, err = spent.Add(also); err != nil {
			return money.Money{}, err
		}
	}
	return spent, nil
}

// spentTogether adds up the transactions that at least one of the parts counts. From one day on which a part begins or
// ends to the next the same budgets count.
func (p picture) spentTogether(parts []part) (money.Money, error) {
	total := money.Zero(p.base)
	var days []time.Time
	for _, o := range parts {
		days = append(days, o.start, o.end)
	}
	slices.SortFunc(days, time.Time.Compare)
	days = slices.CompactFunc(days, time.Time.Equal)
	for i := 1; i < len(days); i++ {
		start, end := days[i-1], days[i]
		var counting []budgeting.Status
		for _, o := range parts {
			if !o.start.After(start) && !o.end.Before(end) {
				counting = append(counting, budgeting.Status{Budget: o.budget})
			}
		}
		if len(counting) == 0 {
			continue
		}
		spent := budgetview.PrepareSummarySpending(budgetview.SummarySpendingInput{
			Ledger: p.ratedIn(start, end), Categories: p.figures.Categories, Statuses: counting,
			Start: start, End: end, Now: p.now, Rates: p.rates, Base: p.base,
		})
		if !spent.Known {
			return total, issueErr(spent.Issues, "sum what budgets spent together")
		}
		if err := nonRateIssueErr(spent.Issues); err != nil {
			return total, err
		}
		var err error
		if total, err = total.Add(spent.Amount); err != nil {
			return total, err
		}
	}
	return total, nil
}

// ratedIn returns the transactions of some days that have an exchange rate.
func (p picture) ratedIn(start, end time.Time) []domain.Transaction {
	if start.Equal(p.from) && end.Equal(p.to) {
		return p.ratedMonth
	}
	return booked(p.ratedTxns, start, end)
}

// booked returns the transactions from a day to the day before another. A page asks for one period of ten years, so it
// copies nothing else.
func booked(all []domain.Transaction, start, end time.Time) []domain.Transaction {
	var in []domain.Transaction
	for i := range all {
		if dateutil.InRange(all[i].Date, start, end) {
			in = append(in, all[i])
		}
	}
	return in
}

// alsoGone is what is gone of budgets with the same days besides what they spent: bills that were paid by transfer and
// what was put aside for later ones, less the bills that were paid from what had been put aside.
func (p picture) alsoGone(parts []part, start, end time.Time) (money.Money, error) {
	budgets, scopes := make([]domain.Budget, len(parts)), make([]domain.Budget, len(parts))
	for i, o := range parts {
		budgets[i], scopes[i] = o.budget, o.tracking()
	}
	union, until := budgeting.PrepareSpendUnion(p.figures.Categories, budgets), budgeting.CountedUntil(start, end, p.now)
	paid := booked(p.ratedIn(start, end), start, until)
	counted, _ := split(paid, func(t domain.Transaction) bool {
		_, counts, _ := union.Contribution(budgeting.WholeIn(t, p.rates, p.base))
		return counts
	})
	return budgeting.AlsoGoneTogether(scopes, p.figures.Recurring, paid, counted, p.figures.Known(), start, end, p.now, p.base, p.rates)
}

// monthEnd is what the spending budgets have left of their periods that ended in a month. It is the one answer for the
// end of that month, for Budgets when it looks back at it, and for the income of the month after.
type monthEnd struct {
	ended []endedPart
	// left is what all of them have left together, negative when they are over. stays is the part of the budgets
	// that carry over, pooled enters the shared overflow pool, and the rest is goes and added, see Closing.
	// uncovered is how much of stays is not backed by left because reset or pool budgets overspent. The
	// currencies without a rate are of the budgets that are left out.
	left, stays, pooled, goes, added, uncovered kernel.Total
	poolEligible                                int64
}

// endedPart is a period of a budget that is over, with what it alone truly left.
type endedPart struct {
	part
	carries bool
	mode    domain.RolloverMode
	left    money.Money
	// base and extra are what it allowed: the plan, and what was carried in or raised. topup is the part of extra
	// that came from no other budget.
	base, extra, topup money.Money
	// noRate are the currencies that keep the amounts from being worked out. There are none then.
	noRate []string
}

// monthEndViews includes p.views plus any soft-removed budget that was still active during (after, until],
// each evaluated with the direction it held at the end of that window.
func (p picture) monthEndViews(after, until time.Time) []budgeting.ViewBudget {
	day := lastDay(until)
	out := make([]budgeting.ViewBudget, 0, len(p.views))
	seen := make(map[string]bool, len(p.views))
	for _, v := range p.views {
		seen[v.Budget.ID] = true
		if budgeting.DirectionOn(v.Budget, day) != v.Budget.Direction {
			own := p.figures
			own.Period, _ = p.figures.Period.For(v.Budget, until)
			v = p.measured(budgeting.WithDirectionOf(v.Budget, day), own)
		}
		out = append(out, v)
	}
	for _, b := range p.all {
		if seen[b.ID] || b.EndedOn.IsZero() || !dateutil.DayStart(b.EndedOn).After(after) {
			continue
		}
		if !b.EffectiveFrom.IsZero() && !dateutil.DayStart(b.EffectiveFrom).Before(until) {
			continue
		}
		if len(budgeting.ViewBudgets([]domain.Budget{b}, p.member)) == 0 {
			continue
		}
		own := p.figures
		own.Period, _ = p.figures.Period.For(b, until)
		out = append(out, p.measured(budgeting.WithDirectionOf(b, day), own))
	}
	return out
}

// monthEnd looks at the periods that ended after one day and by another, see budgeting.EndedIn.
func (p picture) monthEnd(r kernel.Reader, after, until time.Time) (monthEnd, error) {
	return p.monthEndWith(after, until, func(amounts []money.Money) (kernel.Total, error) {
		return p.sum(r, amounts)
	})
}

func (p picture) endedPartsForWindow(views []budgeting.ViewBudget, after, until time.Time) (ended []endedPart, stay, poolMiss, goesOn []string, err error) {
	for _, v := range views {
		if v.Budget.IsSaving() || v.Budget.TrackingOnly {
			continue
		}
		parts, err := p.endedParts(v, after, until)
		if err != nil {
			return nil, nil, nil, nil, err
		}
		for _, o := range parts {
			if len(p.flexSpans) > 0 && !o.end.IsZero() && inFlexSpan(o.end, p.flexSpans) {
				continue
			}
			switch {
			case len(o.noRate) == 0:
				ended = append(ended, o)
			case o.mode == domain.RolloverCategory:
				stay = append(stay, o.noRate...)
			case o.mode == domain.RolloverPool:
				poolMiss = append(poolMiss, o.noRate...)
			default:
				goesOn = append(goesOn, o.noRate...)
			}
		}
	}
	return ended, stay, poolMiss, goesOn, nil
}

func (p picture) monthEndWith(after, until time.Time, sum func([]money.Money) (kernel.Total, error)) (monthEnd, error) {
	var out monthEnd
	views := p.monthEndViews(after, until)
	ended, stay, poolMiss, goesOn, err := p.endedPartsForWindow(views, after, until)
	if err != nil {
		return out, err
	}
	out.ended = ended
	if out.left, err = p.leftTogetherWith(out.ended, sum); err != nil {
		return out, err
	}
	keep, nonCat := split(out.ended, func(o endedPart) bool { return o.mode == domain.RolloverCategory })
	pool, _ := split(nonCat, func(o endedPart) bool { return o.mode == domain.RolloverPool })
	if out.stays, err = p.leftTogetherWith(keep, sum); err != nil {
		return out, err
	}
	var nonCatTopups, poolTopups []money.Money
	for _, o := range nonCat {
		nonCatTopups = append(nonCatTopups, o.topup)
		if o.mode == domain.RolloverPool {
			poolTopups = append(poolTopups, o.topup)
		}
	}
	if out.added, err = sum(nonCatTopups); err != nil {
		return out, err
	}
	residual, err := out.left.Amount.Sub(out.stays.Amount)
	if err != nil {
		return out, err
	}
	residualAmt := max(residual.Amount, 0)
	out.added.Amount.Amount = min(out.added.Amount.Amount, residualAmt)
	fundedResidual := residualAmt - out.added.Amount.Amount
	keepAndPoolLeft, err := p.leftTogetherWith(slices.Concat(keep, pool), sum)
	if err != nil {
		return out, err
	}
	poolAfterCat, err := keepAndPoolLeft.Amount.Sub(out.stays.Amount)
	if err != nil {
		return out, err
	}
	poolTopupTotal, err := sum(poolTopups)
	if err != nil {
		return out, err
	}
	poolNet, err := poolAfterCat.Sub(poolTopupTotal.Amount)
	if err != nil {
		return out, err
	}
	poolEligible := max(0, poolNet.Amount)
	pooledAmt := min(poolEligible, fundedResidual)
	uncoveredDiff, err := out.stays.Amount.Sub(out.left.Amount)
	if err != nil {
		return out, err
	}
	billMiss := unratedBillMissing(views, p.unratedBills, p.figures.Accounts, p.rates, p.base, after, until)
	out.poolEligible = poolEligible
	out.pooled.Amount = money.New(pooledAmt, p.base)
	out.goes.Amount = money.New(fundedResidual-pooledAmt, p.base)
	out.uncovered.Amount = money.New(max(0, uncoveredDiff.Amount), p.base)
	out.stays.Missing = p.missing(stay)
	out.pooled.Missing = p.missing(slices.Concat(poolMiss, billMiss))
	out.goes.Missing = p.missing(goesOn)
	out.left.Missing = p.missing(slices.Concat(stay, poolMiss, goesOn, billMiss))
	out.uncovered.Missing = out.left.Missing
	return out, nil
}

// leftTogether is what the parts allowed less what is gone of them as one.
func (p picture) leftTogether(r kernel.Reader, ended []endedPart) (kernel.Total, error) {
	return p.leftTogetherWith(ended, func(amounts []money.Money) (kernel.Total, error) {
		return p.sum(r, amounts)
	})
}

func (p picture) leftTogetherWith(ended []endedPart, sum func([]money.Money) (kernel.Total, error)) (kernel.Total, error) {
	var allowed []money.Money
	parts := make([]part, len(ended))
	for i, o := range ended {
		parts[i], allowed = o.part, append(allowed, o.base, o.extra)
	}
	total, err := sum(allowed)
	if err != nil {
		return total, err
	}
	gone, err := p.goneTogether(parts)
	if err != nil {
		return total, err
	}
	total.Amount, err = total.Amount.Sub(gone)
	return total, err
}

// endedParts returns the periods of v.Budget that ended after one day and by another, until one that cannot be worked out.
// For a budget that carries over (rollover or envelope), each period's limit already includes the prior period's ending
// balance, so only the last period counts instead of summing cumulative balances multiple times.
func (p picture) endedParts(v budgeting.ViewBudget, after, until time.Time) (out []endedPart, err error) {
	for _, span := range budgeting.EndedIn(v.Budget, after, until, p.weekStart, p.payday) {
		if _, active := budgeting.ActiveRange(v.Budget, span.Start, span.End); !active {
			continue // The budget had not begun.
		}
		cur := v
		if !cur.Start.Equal(span.Start) {
			cur = p.at(v.Budget, span.Start)
		}
		mode := budgeting.RolloverModeOn(v.Budget, span.Start, p.calendar.method)
		carries := p.figures.CarriesOn(v.Budget, span.Start)
		switch {
		case carries:
			mode = domain.RolloverCategory
		case mode == domain.RolloverCategory:
			// RolloverStart or CarriedUntil says this period did not carry over.
			mode = domain.RolloverReset
		}
		if carries {
			since, _ := budgeting.CarriedSince(v.Budget, span.Start, p.figures.Period)
			out = slices.DeleteFunc(out, func(o endedPart) bool { return o.carries && !o.start.Before(since) })
		}
		if !cur.Valid {
			return append(out, endedPart{part: part{end: span.End}, carries: carries, mode: mode, noRate: p.figures.Unrated(cur)}), nil
		}
		o := endedPart{part: part{budget: v.Budget, covers: cur.Covers, start: span.Start, end: span.End}, carries: carries, mode: mode, base: cur.Status.Base}
		if o.left, err = budgeting.StatusLeft(cur.Status); err != nil {
			return nil, err
		}
		if o.extra, err = cur.Status.Limit.Sub(o.base); err != nil {
			return nil, err
		}
		o.topup = money.New(max(v.Budget.PeriodTopups[span.Start.Format(time.DateOnly)], 0), o.base.Currency)
		out = append(out, o)
	}
	return out, nil
}
