// SPDX-License-Identifier: MIT

package budgets

import (
	"maps"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// releasedCarry is what had stayed in budgets that no longer carry it into this month:
// either they stopped carrying in this month or period, or they ended by this month's first day.
func (p picture) releasedCarry(month time.Time) (kernel.Total, error) {
	next := dateutil.AddMonths(month, 1)
	sum := money.Zero(p.base)
	var missing []string
	for _, b := range p.all {
		if !releaseEligible(b, month, next) {
			continue
		}
		endedNow := !b.EndedOn.IsZero() && dateutil.DayStart(b.EndedOn).Equal(month)
		if !b.EndedOn.IsZero() && !endedNow {
			continue
		}
		monthKey := month.Format(time.DateOnly)
		if amt, ok := b.ReleasedCarry[monthKey]; ok {
			conv, miss, err := p.savedRelease(b, month, amt)
			if err != nil {
				return kernel.Total{}, err
			}
			if len(miss) > 0 {
				missing = append(missing, miss...)
				continue
			}
			if !conv.IsZero() {
				if sum, err = sum.Add(conv); err != nil {
					return kernel.Total{}, err
				}
			}
			continue
		}
		conv, miss, err := p.releasedLive(b, month, next, endedNow)
		if err != nil {
			return kernel.Total{}, err
		}
		if len(miss) > 0 {
			missing = append(missing, miss...)
			continue
		}
		if !conv.IsZero() {
			if sum, err = sum.Add(conv); err != nil {
				return kernel.Total{}, err
			}
		}
	}
	return kernel.Total{Amount: sum, Missing: p.missing(missing)}, nil
}

// releasedLive evaluates released carry for records without a saved ReleasedCarry entry.
func (p picture) releasedLive(b domain.Budget, month, next time.Time, endedNow bool) (money.Money, []string, error) {
	own := p.figures
	own.ShowPrior, own.PeriodIndex = false, nil
	own.Period, _ = p.figures.Period.For(b, p.to)
	curStart, _ := budgeting.RangeOn(b, own.Period.Anchor, p.weekStart, p.payday)

	var prev domain.Budget
	var at time.Time
	if until, was, ok := stoppedCarryIn(b, month, next, curStart, p.figures); ok {
		prev, at = priorCarryBudget(b, until, was), until
	} else if endedNow && p.figures.CarriesOn(b, curStart) {
		prev, at = b, curStart
	} else {
		return money.Zero(p.base), nil, nil
	}
	prev.EndedOn = time.Time{} // evaluate what b carried before removal ended it
	own.Period.Anchor = at
	v := p.measured(budgeting.WithDirectionOf(prev, month), own)
	if !v.Valid {
		return money.Money{}, p.figures.Unrated(v), nil
	}
	conv := money.Zero(p.base)
	if v.HasCarry && !v.Carry.IsZero() {
		var err error
		conv, err = p.rates.Convert(v.Carry, p.base)
		if currency.NoRate(err) {
			return money.Money{}, []string{v.Carry.Currency}, nil
		}
		if err != nil {
			return money.Money{}, nil, err
		}
	}
	if endedNow && at.Before(month) && dateutil.AddMonths(at, 1).Before(v.End) {
		delta, unrated, err := p.priorCarryDelta(prev, v.Covers, at, month)
		if err != nil || len(unrated) > 0 {
			return money.Money{}, unrated, err
		}
		if conv, err = conv.Add(delta); err != nil {
			return money.Money{}, nil, err
		}
	}
	return conv, nil, nil
}

// priorCarryDelta returns what a multi-month period (quarterly or yearly) added from its own plan
// minus what was gone during the finished months before month, so deleting the budget mid-period
// releases only what actually remained entering month.
func (p picture) priorCarryDelta(b domain.Budget, covers map[string]bool, start, month time.Time) (money.Money, []string, error) {
	b = budgeting.WithDirectionOf(b, month.AddDate(0, 0, -1))
	if len(p.unratedTxns) > 0 {
		seen := budgeting.CoverageOf([]domain.Budget{b}, p.figures.Categories)
		var codes []string
		for _, t := range p.unratedTxns {
			if (!t.IsExpense() && !t.IsMoneyBack()) || !t.CountsInReports() || !dateutil.InRange(t.Date, start, month) {
				continue
			}
			if seen.Counts(t, nil) {
				codes = append(codes, t.Amount.Currency)
			}
		}
		if len(codes) > 0 {
			return money.Money{}, codes, nil
		}
	}
	priorPlan, err := budgeting.PlanOf(b, start, month, p.rates)
	if currency.NoRate(err) {
		return money.Money{}, []string{b.Limit.Currency}, nil
	}
	if err != nil {
		return money.Money{}, nil, err
	}
	activeStart, active := budgeting.ActiveRange(b, start, month)
	if !active {
		return priorPlan, nil, nil
	}
	priorGone, err := p.goneTogether([]part{{budget: b, covers: covers, start: activeStart, end: month}})
	if currency.NoRate(err) {
		return money.Money{}, noRateIn(err), nil
	}
	if err != nil {
		return money.Money{}, nil, err
	}
	delta, err := priorPlan.Sub(priorGone)
	return delta, nil, err
}

func stoppedCarryIn(b domain.Budget, month, next, curStart time.Time, figures budgeting.ViewInput) (time.Time, domain.CarriedOver, bool) {
	if len(b.CarriedUntil) == 0 || figures.CarriesOn(b, curStart) {
		return time.Time{}, domain.CarriedOver{}, false
	}
	var best time.Time
	var bestWas domain.CarriedOver
	var found bool
	for key, was := range b.CarriedUntil {
		day, err := time.Parse(time.DateOnly, key)
		if err != nil || day.After(curStart) {
			continue
		}
		if !was.EffectiveMonth.IsZero() && !dateutil.MonthStart(dateutil.DayStart(was.EffectiveMonth)).Equal(month) {
			continue
		}
		_, dayEnd := budgeting.RangeOn(b, day, figures.Period.WeekStart, figures.Period.PayCycleAnchor)
		endsInMonth := dayEnd.After(month) && !dayEnd.After(next)
		if !day.Equal(curStart) && !dateutil.InRange(day, month, next) && !endsInMonth {
			continue
		}
		if !found || day.After(best) {
			best, bestWas, found = day, was, true
		}
	}
	return best, bestWas, found
}

func priorCarryBudget(b domain.Budget, until time.Time, was domain.CarriedOver) domain.Budget {
	key := until.Format(time.DateOnly)
	prev := b
	prev.Rollover = true
	prev.RolloverStart = was.Since
	prev.RolloverCapPeriods = was.CapPeriods
	prev.CarriedUntil = make(map[string]domain.CarriedOver, len(b.CarriedUntil))
	maps.Copy(prev.CarriedUntil, b.CarriedUntil)
	maps.DeleteFunc(prev.CarriedUntil, func(k string, _ domain.CarriedOver) bool { return k >= key })
	if len(prev.CarriedUntil) == 0 {
		prev.CarriedUntil = nil
	}
	return prev
}

func (p picture) openDebtBills(phase Phase) []budgeting.OpenDebtBill {
	if phase != Current {
		return nil
	}
	var out []budgeting.OpenDebtBill
	for _, v := range p.views {
		if v.Budget.IsSaving() || v.Budget.TrackingOnly || !v.Valid {
			continue
		}
		for _, item := range v.Committed.Items {
			if item.Smoothed || !item.Amount.IsPositive() {
				continue
			}
			out = append(out, budgeting.OpenDebtBill{RecurringID: item.RecurringID, Due: item.Due, Amount: item.Amount})
		}
	}
	return out
}

// savedRelease converts a saved ReleasedCarry entry to base currency. When an active weekly
// budget stopped in a later week of month and a past-month view anchors on an earlier week
// belonging to that same carry run, it subtracts that week's carry so the released money is not double-counted.
func (p picture) savedRelease(b domain.Budget, month time.Time, amt int64) (money.Money, []string, error) {
	rel := money.New(amt, b.Limit.Currency)
	if b.EndedOn.IsZero() {
		own := p.figures
		own.ShowPrior, own.PeriodIndex = false, nil
		own.Period, _ = p.figures.Period.For(b, p.to)
		curStart, _ := budgeting.RangeOn(b, own.Period.Anchor, p.weekStart, p.payday)
		if p.figures.CarriesOn(b, curStart) && carryingBeforeStopIn(b, month, curStart) {
			own.Period.Anchor = curStart
			v := p.measured(budgeting.WithDirectionOf(b, month), own)
			if !v.Valid {
				return money.Money{}, p.figures.Unrated(v), nil
			}
			if v.HasCarry && !v.Carry.IsZero() {
				var err error
				if rel, err = rel.Sub(v.Carry); err != nil {
					return money.Money{}, nil, err
				}
			}
		}
	}
	if rel.IsZero() {
		return money.Zero(p.base), nil, nil
	}
	conv, err := p.rates.Convert(rel, p.base)
	if currency.NoRate(err) {
		return money.Money{}, []string{b.Limit.Currency}, nil
	}
	return conv, nil, err
}

func carryingBeforeStopIn(b domain.Budget, month, curStart time.Time) bool {
	for key, was := range b.CarriedUntil {
		if was.EffectiveMonth.IsZero() || !dateutil.MonthStart(dateutil.DayStart(was.EffectiveMonth)).Equal(month) {
			continue
		}
		stopDay, err := time.Parse(time.DateOnly, key)
		if err != nil {
			continue
		}
		if stopDay.After(curStart) && b.RolloverStart.Before(stopDay) {
			return true
		}
	}
	return false
}

func stoppedBeforeStartIn(b domain.Budget, month, rollStart time.Time) bool {
	for key, was := range b.CarriedUntil {
		if was.EffectiveMonth.IsZero() || !dateutil.MonthStart(dateutil.DayStart(was.EffectiveMonth)).Equal(month) {
			continue
		}
		stopDay, err := time.Parse(time.DateOnly, key)
		if err != nil {
			continue
		}
		if !rollStart.Before(stopDay) {
			return true
		}
	}
	return false
}

func withReleasedCarry(b domain.Budget, monthKey string, amount int64) domain.Budget {
	released := maps.Clone(b.ReleasedCarry)
	if released == nil {
		released = make(map[string]int64, 1)
	}
	released[monthKey] = amount
	b.ReleasedCarry = released
	return b
}

func (p picture) carryReleaseValue(b domain.Budget, curStart, month time.Time, withPriorDelta bool) (int64, bool, error) {
	own := p.figures
	own.ShowPrior, own.PeriodIndex = false, nil
	own.Period.Anchor = curStart
	v := p.measured(budgeting.WithDirectionOf(b, month), own)
	if !v.Valid {
		return 0, false, nil
	}
	var amt int64
	if v.HasCarry {
		amt = v.Carry.Amount
	}
	if !withPriorDelta || !curStart.Before(month) || !dateutil.AddMonths(curStart, 1).Before(v.End) {
		return amt, true, nil
	}
	delta, unrated, err := p.priorCarryDelta(b, v.Covers, curStart, month)
	if err != nil || len(unrated) > 0 {
		return 0, false, err
	}
	conv, err := p.rates.Convert(delta, b.Limit.Currency)
	if err != nil {
		if currency.NoRate(err) {
			return 0, false, nil
		}
		return 0, false, err
	}
	if amt, err = money.Add(amt, conv.Amount); err != nil {
		return 0, false, err
	}
	return amt, true, nil
}

// recordRemovedCarry saves b's released carry balance for the month of day before b is ended.
// If b had already stopped carrying earlier in the same month, a multi-month budget also releases
// the plan minus spending delta from the earlier months of its running period.
func (s service) recordRemovedCarry(tx *kernel.Tx, in calendar, b domain.Budget, day time.Time) (domain.Budget, error) {
	month := dateutil.MonthStart(dateutil.DayStart(day))
	next := dateutil.AddMonths(month, 1)
	if !releaseEligible(b, month, next) {
		return b, nil
	}
	p, err := s.picture(tx, View{From: month, To: lastDay(next)})
	if err != nil {
		return b, err
	}
	eval := b.WithBaseCurrency(in.base)
	curStart, curEnd := budgeting.RangeOn(eval, in.of(eval).day, in.weekStart, in.payday)
	monthKey := month.Format(time.DateOnly)
	prevAmt, already := b.ReleasedCarry[monthKey]
	if !p.figures.CarriesOn(eval, curStart) {
		if !already || !curStart.Before(month) || !dateutil.AddMonths(curStart, 1).Before(curEnd) {
			return b, nil
		}
		own := p.figures
		own.ShowPrior, own.PeriodIndex = false, nil
		own.Period.Anchor = curStart
		v := p.measured(budgeting.WithDirectionOf(eval, month), own)
		if !v.Valid {
			return b, nil
		}
		delta, unrated, err := p.priorCarryDelta(eval, v.Covers, curStart, month)
		if err != nil || len(unrated) > 0 {
			return b, err
		}
		conv, err := p.rates.Convert(delta, eval.Limit.Currency)
		if err != nil {
			if currency.NoRate(err) {
				return b, nil
			}
			return b, err
		}
		sum, err := money.Add(prevAmt, conv.Amount)
		if err != nil {
			return b, err
		}
		return withReleasedCarry(b, monthKey, sum), nil
	}
	if already {
		return b, nil
	}
	amt, ok, err := p.carryReleaseValue(eval, curStart, month, true)
	if err != nil || !ok {
		return b, err
	}
	return withReleasedCarry(b, monthKey, amt), nil
}

// recordStoppedCarry saves before's released carry balance for the month of day on b when b stops
// carrying over or leaves Envelopes. Multi-month budgets release only their opening carry here,
// because their running period's own plan and spending stay active.
func (s service) recordStoppedCarry(tx *kernel.Tx, beforeCal calendar, b, before domain.Budget, day time.Time) (domain.Budget, error) {
	month := dateutil.MonthStart(dateutil.DayStart(day))
	next := dateutil.AddMonths(month, 1)
	if !releaseEligible(before, month, next) {
		return b, nil
	}
	monthKey := month.Format(time.DateOnly)
	prevAmt, already := b.ReleasedCarry[monthKey]
	if already && !stoppedBeforeStartIn(before, month, dateutil.DayStart(before.RolloverStart)) {
		return b, nil
	}
	p, err := s.picture(tx, View{From: month, To: lastDay(next)})
	if err != nil {
		return b, err
	}
	p.calendar.method = beforeCal.method
	p.figures.HouseholdMethod = beforeCal.method
	eval := before.WithBaseCurrency(beforeCal.base)
	curStart, _ := budgeting.RangeOn(eval, beforeCal.of(eval).day, beforeCal.weekStart, beforeCal.payday)
	if !p.figures.CarriesOn(eval, curStart) {
		return b, nil
	}
	amt, ok, err := p.carryReleaseValue(eval, curStart, month, false)
	if err != nil || !ok {
		return b, err
	}
	if already {
		sum, err := money.Add(prevAmt, amt)
		if err != nil {
			return b, err
		}
		amt = sum
	}
	return withReleasedCarry(b, monthKey, amt), nil
}

func releaseEligible(b domain.Budget, month, next time.Time) bool {
	if b.TrackingOnly || budgeting.Unusable(b) != nil {
		return false
	}
	if !b.EffectiveFrom.IsZero() && !dateutil.DayStart(b.EffectiveFrom).Before(next) {
		return false
	}
	return !budgeting.DirectionOn(b, month.AddDate(0, 0, -1)).IsSaving()
}

func withDirectionOn(list []domain.Budget, day time.Time) []domain.Budget {
	out := make([]domain.Budget, len(list))
	for i, b := range list {
		out[i] = budgeting.WithDirectionOf(b, day)
	}
	return out
}
