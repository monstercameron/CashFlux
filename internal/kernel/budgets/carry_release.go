// SPDX-License-Identifier: MIT

package budgets

import (
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

type carryStop struct {
	day time.Time
	was domain.CarriedOver
}

// releasedCarry is what had stayed in budgets that no longer carry it into this month:
// either they stopped carrying in this month or period, or they ended by this month's first day.
// Stop boundaries are evaluated live against the current ledger so backdated edits, future-month
// stops, and synced offline transactions never leave stale released amounts.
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
		own := p.figures
		own.ShowPrior, own.PeriodIndex = false, nil
		own.Period, _ = p.figures.Period.For(b, p.to)
		curStart, _ := budgeting.RangeOn(b, own.Period.Anchor, p.weekStart, p.payday)

		var conv money.Money
		var miss []string
		var err error
		if stops := p.monthStops(b, month, next, curStart); len(stops) > 0 {
			conv, miss, err = p.releasedFromStops(b, month, curStart, endedNow, stops, own)
		} else if budgeting.DirectionOn(b, month.AddDate(0, 0, -1)).IsSaving() {
			continue
		} else if amt, ok := b.ReleasedCarry[month.Format(time.DateOnly)]; ok {
			conv, miss, err = p.savedRelease(b, month, amt)
		} else if endedNow && p.figures.CarriesOn(b, curStart) {
			conv, miss, err = p.releasedLive(b, month, curStart, own)
		} else {
			continue
		}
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

func hasStopForMonth(b domain.Budget, month time.Time) bool {
	month = dateutil.MonthStart(dateutil.DayStart(month))
	for _, was := range b.CarriedUntil {
		if !was.EffectiveMonth.IsZero() && dateutil.MonthStart(dateutil.DayStart(was.EffectiveMonth)).Equal(month) {
			return true
		}
	}
	return false
}

func (p picture) monthStops(b domain.Budget, month, next, curStart time.Time) []carryStop {
	if len(b.CarriedUntil) == 0 {
		return nil
	}
	var out []carryStop
	for key, was := range b.CarriedUntil {
		if was.EffectiveMonth.IsZero() || !dateutil.MonthStart(dateutil.DayStart(was.EffectiveMonth)).Equal(month) {
			continue
		}
		day, err := time.Parse(time.DateOnly, key)
		if err != nil {
			continue
		}
		out = append(out, carryStop{day: day, was: was})
	}
	if len(out) > 0 {
		slices.SortFunc(out, func(a, c carryStop) int { return a.day.Compare(c.day) })
		return out
	}
	// Legacy stop entries without EffectiveMonth: only when no EffectiveMonth stop exists for
	// month and b is no longer carrying. Take at most the single latest matching entry so
	// CapCarry entries (which leave EffectiveMonth zero) never double-release.
	if p.figures.CarriesOn(b, curStart) {
		return nil
	}
	var best carryStop
	found := false
	for key, was := range b.CarriedUntil {
		if !was.EffectiveMonth.IsZero() {
			continue
		}
		day, err := time.Parse(time.DateOnly, key)
		if err != nil || day.After(curStart) {
			continue
		}
		_, dayEnd := budgeting.RangeOn(b, day, p.weekStart, p.payday)
		endsInMonth := dayEnd.After(month) && !dayEnd.After(next)
		if day.Equal(curStart) || dateutil.InRange(day, month, next) || endsInMonth {
			if !found || day.After(best.day) {
				best = carryStop{day: day, was: was}
				found = true
			}
		}
	}
	if !found {
		return nil
	}
	return []carryStop{best}
}

func (p picture) releasedFromStops(b domain.Budget, month, curStart time.Time, endedNow bool, stops []carryStop, own budgeting.ViewInput) (money.Money, []string, error) {
	total := money.Zero(p.base)
	carriesCur := !endedNow && p.figures.CarriesOn(b, curStart)
	for i, st := range stops {
		if budgeting.DirectionOn(b, st.day.AddDate(0, 0, -1)).IsSaving() ||
			(st.day.Before(month) && budgeting.DirectionOn(b, month.AddDate(0, 0, -1)).IsSaving()) {
			continue
		}
		prev := priorCarryBudget(b, st.day, st.was)
		prev.EndedOn = time.Time{}
		stopOwn := own
		stopOwn.Period.Anchor = st.day
		v := p.measured(budgeting.WithDirectionOf(prev, month), stopOwn)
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
		if carriesCur && st.day.After(curStart) && (st.was.Since.IsZero() || !curStart.Before(st.was.Since)) {
			curOwn := own
			curOwn.Period.Anchor = curStart
			cv := p.measured(budgeting.WithDirectionOf(b, month), curOwn)
			if !cv.Valid {
				return money.Money{}, p.figures.Unrated(cv), nil
			}
			if cv.HasCarry && !cv.Carry.IsZero() {
				sub, err := p.rates.Convert(cv.Carry, p.base)
				if currency.NoRate(err) {
					return money.Money{}, []string{cv.Carry.Currency}, nil
				}
				if err != nil {
					return money.Money{}, nil, err
				}
				if conv, err = conv.Sub(sub); err != nil {
					return money.Money{}, nil, err
				}
			}
		}
		if endedNow && i == len(stops)-1 && st.day.Before(month) && dateutil.AddMonths(st.day, 1).Before(v.End) {
			delta, unrated, err := p.priorCarryDelta(prev, v.Covers, st.day, month)
			if err != nil || len(unrated) > 0 {
				return money.Money{}, unrated, err
			}
			if conv, err = conv.Add(delta); err != nil {
				return money.Money{}, nil, err
			}
		}
		var err error
		if total, err = total.Add(conv); err != nil {
			return money.Money{}, nil, err
		}
	}
	return total, nil, nil
}

// releasedLive evaluates released carry for pre-F3 deleted records without a CarriedUntil stop entry.
func (p picture) releasedLive(b domain.Budget, month, curStart time.Time, own budgeting.ViewInput) (money.Money, []string, error) {
	prev := b
	prev.EndedOn = time.Time{} // evaluate what b carried before removal ended it
	own.Period.Anchor = curStart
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
	if curStart.Before(month) && dateutil.AddMonths(curStart, 1).Before(v.End) {
		delta, unrated, err := p.priorCarryDelta(prev, v.Covers, curStart, month)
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

func priorCarryBudget(b domain.Budget, until time.Time, was domain.CarriedOver) domain.Budget {
	key := until.Format(time.DateOnly)
	prev := b
	prev.Rollover = true
	prev.RolloverMode = domain.RolloverCategory
	prev.RolloverModeHistory = nil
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

// savedRelease converts a legacy saved ReleasedCarry entry to base currency for pre-F3 records
// that have no CarriedUntil stop boundary for month.
func (p picture) savedRelease(b domain.Budget, month time.Time, amt int64) (money.Money, []string, error) {
	rel := money.New(amt, b.Limit.Currency)
	if b.EndedOn.IsZero() {
		own := p.figures
		own.ShowPrior, own.PeriodIndex = false, nil
		own.Period, _ = p.figures.Period.For(b, p.to)
		curStart, _ := budgeting.RangeOn(b, own.Period.Anchor, p.weekStart, p.payday)
		if p.figures.CarriesOn(b, curStart) {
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

func releaseEligible(b domain.Budget, month, next time.Time) bool {
	if b.TrackingOnly || budgeting.Unusable(b) != nil {
		return false
	}
	return b.EffectiveFrom.IsZero() || dateutil.DayStart(b.EffectiveFrom).Before(next)
}

func withDirectionOn(list []domain.Budget, day time.Time) []domain.Budget {
	out := make([]domain.Budget, len(list))
	for i, b := range list {
		out[i] = budgeting.WithDirectionOf(b, day)
	}
	return out
}
