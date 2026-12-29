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
		if b.TrackingOnly || budgeting.Unusable(b) != nil {
			continue
		}
		if !b.EffectiveFrom.IsZero() && !dateutil.DayStart(b.EffectiveFrom).Before(next) {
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

		var prev domain.Budget
		var at time.Time
		if until, was, ok := stoppedCarryIn(b, month, next, curStart, p.figures); ok {
			prev, at = priorCarryBudget(b, until, was), until
		} else if endedNow && p.figures.CarriesOn(b, curStart) {
			prev, at = b, curStart
		} else {
			continue
		}
		prev.EndedOn = time.Time{} // evaluate what b carried before removal ended it
		own.Period.Anchor = at
		v := p.measured(budgeting.WithDirectionOf(prev, month), own)
		if !v.Valid {
			missing = append(missing, p.figures.Unrated(v)...)
			continue
		}
		conv := money.Zero(p.base)
		if v.HasCarry && !v.Carry.IsZero() {
			var err error
			conv, err = p.rates.Convert(v.Carry, p.base)
			if currency.NoRate(err) {
				missing = append(missing, v.Carry.Currency)
				continue
			}
			if err != nil {
				return kernel.Total{}, err
			}
		}
		if endedNow && at.Before(month) && dateutil.AddMonths(at, 1).Before(v.End) {
			delta, unrated, err := p.priorCarryDelta(prev, v.Covers, at, month)
			if err != nil {
				return kernel.Total{}, err
			}
			if len(unrated) > 0 {
				missing = append(missing, unrated...)
				continue
			}
			if conv, err = conv.Add(delta); err != nil {
				return kernel.Total{}, err
			}
		}
		if conv.IsZero() {
			continue
		}
		var err error
		if sum, err = sum.Add(conv); err != nil {
			return kernel.Total{}, err
		}
	}
	return kernel.Total{Amount: sum, Missing: p.missing(missing)}, nil
}

// priorCarryDelta returns what a multi-month period (quarterly or yearly) added from its own plan
// minus what was gone during the finished months before month, so deleting the budget mid-period
// releases only what actually remained entering month.
func (p picture) priorCarryDelta(b domain.Budget, covers map[string]bool, start, month time.Time) (money.Money, []string, error) {
	b = budgeting.WithDirectionOf(b, month)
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

func withDirectionOn(list []domain.Budget, day time.Time) []domain.Budget {
	out := make([]domain.Budget, len(list))
	for i, b := range list {
		out[i] = budgeting.WithDirectionOf(b, day)
	}
	return out
}
