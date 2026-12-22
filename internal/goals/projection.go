// SPDX-License-Identifier: MIT

package goals

import (
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalinterest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// GrowthProjection is when a goal reaches its target at an expected annual return, which is the
// person's own assumption, and the monthly amount.
type GrowthProjection struct {
	// Months from the first monthly amount until the target is reached (0 = that month, or already
	// there).
	Months int
	// Date is the start plus Months.
	Date time.Time
	// Reachable is false when the target is not reached within a hundred years, or the amounts do
	// not fit.
	Reachable bool
	// MonthsNoGrowth is Months without the return, or 0 when the target is not reached then.
	MonthsNoGrowth int
}

// ProjectWithGrowth projects a goal at annualBips (700 = 7% a year, a twelfth of it each month).
// The first amount is saved at `from`, as in Project, so without a return both give the same date.
func ProjectWithGrowth(currentMinor, targetMinor, monthlyMinor int64, annualBips int, from time.Time) GrowthProjection {
	var out GrowthProjection
	if plain, err := goalinterest.Project(currentMinor, monthlyMinor, targetMinor, money.Rate{}); err == nil {
		out.MonthsNoGrowth = plain.Months
	}
	rate, err := goalinterest.Return(annualBips)
	if err != nil {
		return out
	}
	p, err := goalinterest.Project(currentMinor, monthlyMinor, targetMinor, rate)
	if err != nil || !p.Reached {
		return out
	}
	out.Months, out.Reachable = p.Months, true
	out.Date = dateutil.AddMonthsClamped(from, p.Months)
	return out
}

// SavingFrom is the day from which a goal's monthly amounts are expected: today, or the end of its
// pause.
func SavingFrom(g domain.Goal, now time.Time) time.Time {
	if g.IsPaused(now) {
		return g.PausedUntil
	}
	return now
}

// LinkedYield returns the yield (APY, in percent) that a goal's savings earn: that of the first
// linked account that has one.
func LinkedYield(g domain.Goal, accounts []domain.Account) (float64, bool) {
	for _, id := range g.LinkedAccountIDs() {
		for _, a := range accounts {
			if a.ID == id && a.APY > 0 {
				return a.APY, true
			}
		}
	}
	return 0, false
}

// ProjectWithYield projects a goal whose savings earn a yield, from evaluated coverage and with the
// same start as Project. Interest during a pause is not counted. ok is false when the target is not
// reached within a hundred years; an error means that it is not known.
func (e Evaluation) ProjectWithYield(g domain.Goal, monthly money.Money, apy float64, now time.Time) (p goalinterest.Projection, date time.Time, ok bool, err error) {
	if e.Err != nil {
		return p, date, false, e.Err
	}
	if monthly.Currency != g.TargetAmount.Currency {
		return p, date, false, fmt.Errorf("goals: monthly currency %q != goal currency %q", monthly.Currency, g.TargetAmount.Currency)
	}
	growth, err := goalinterest.Yield(apy)
	if err != nil {
		return p, date, false, err
	}
	p, err = goalinterest.Project(e.Coverage.Covered.Amount, monthly.Amount, g.TargetAmount.Amount, growth)
	if err != nil || !p.Reached {
		return p, date, false, err
	}
	return p, dateutil.AddMonthsClamped(SavingFrom(g, now), p.Months), true, nil
}
