// SPDX-License-Identifier: MIT

// Package planning works out where a saved plan leads: its balance at the end of every month, what it
// earns on the way, and when the money runs out.
//
// Amounts are whole minor units of the household's currency. Percentages are read as the decimal
// number somebody typed, and every amount they produce is rounded once, half away from zero, before
// it is carried on. formal/lean/CashFlux/Planning.lean proves that a plan ends with its start and
// everything that moved.
package planning

import (
	"errors"
	"fmt"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/forecast"
	"github.com/monstercameron/CashFlux/internal/money"
)

// ErrInvalidAssumption means that a plan has an item of an unknown kind, or a percentage that is not a
// number or takes away more than everything.
var ErrInvalidAssumption = errors.New("planning: invalid assumption")

// monthsPerYear is how many equal parts the yearly return is credited in: 12% a year is 1% each
// month, and each month earns on what the months before it earned.
const monthsPerYear = 12

// Summary is what a plan comes to.
type Summary struct {
	// EndBalance is the last balance, or the start of a plan without months.
	EndBalance int64
	// MonthlyNet is what the monthly items come to in the first year.
	MonthlyNet int64
	// RunwayMonths is after how many months the balance falls below zero, when Depletes is set.
	RunwayMonths float64 // float: a number of months to read
	Depletes     bool
}

// ProjectChecked returns the balance at the end of each month. In every month the balance it began with
// earns its return first, if it is above zero, and then the items arrive in their order: money that
// comes in during a month earns nothing in it, and a debt does not shrink by itself. An error returns
// no balances.
func ProjectChecked(p domain.Plan) ([]int64, error) {
	if err := checkPlan(p, p.HorizonMonths); err != nil {
		return nil, err
	}
	if p.HorizonMonths <= 0 {
		return nil, nil
	}
	out := make([]int64, 0, p.HorizonMonths)
	balance := p.StartBalance
	var amounts []int64
	var err error
	for m := 1; m <= p.HorizonMonths; m++ {
		if (m-1)%monthsPerYear == 0 {
			if amounts, err = amountsInYear(p.Items, (m-1)/monthsPerYear); err != nil {
				return nil, fmt.Errorf("planning: month %d: %w", m, err)
			}
		}
		if balance, err = withReturn(balance, p.AnnualReturnPct); err != nil {
			return nil, fmt.Errorf("planning: month %d return: %w", m, err)
		}
		for i, item := range p.Items {
			if item.Kind == domain.PlanItemOneTime && item.Month != m {
				continue
			}
			if balance, err = money.Add(balance, amounts[i]); err != nil {
				return nil, fmt.Errorf("planning: month %d item %d: %w", m, i+1, err)
			}
		}
		out = append(out, balance)
	}
	return out, nil
}

// withReturn adds what a balance earns in a month, which is a twelfth of the yearly percentage. Only
// money that is there earns something. See CashFlux.Planning.earned in formal/lean.
func withReturn(balance int64, pct float64) (int64, error) { // float: a percentage, read exactly
	if balance <= 0 || pct == 0 {
		return balance, nil
	}
	yearly, err := percentage(pct)
	if err != nil {
		return 0, err
	}
	twelfth, err := money.NewRate(1, monthsPerYear)
	if err != nil {
		return 0, err
	}
	earned, err := yearly.Mul(twelfth).Of(balance, money.RoundHalfAwayFromZero)
	if err != nil {
		return 0, err
	}
	return money.Add(balance, earned)
}

// percentage reads a percentage and refuses one that takes away more than everything.
func percentage(pct float64) (money.Rate, error) { // float: read as the decimal number it stands for
	rate, err := money.Percent(pct)
	if err != nil || pct < -100 {
		return money.Rate{}, fmt.Errorf("%w: %v percent", ErrInvalidAssumption, pct)
	}
	return rate, nil
}

// amountsInYear returns what each item comes to in a year of the plan, the first being 0. A monthly
// amount changes once a year, on the anniversary, and is worked out from the first one, so that
// rounding does not add up. A one-time amount does not change.
func amountsInYear(items []domain.PlanItem, year int) ([]int64, error) {
	out := make([]int64, len(items))
	for i, item := range items {
		out[i] = item.Amount
		if item.Kind != domain.PlanItemRecurring || item.AnnualGrowthPct == 0 || item.Amount == 0 || year == 0 {
			continue
		}
		if _, err := percentage(item.AnnualGrowthPct); err != nil {
			return nil, fmt.Errorf("item %d: %w", i+1, err)
		}
		factor, err := money.Growth(item.AnnualGrowthPct)
		if err == nil {
			factor, err = factor.Pow(year)
		}
		if err == nil {
			out[i], err = factor.Of(item.Amount, money.RoundHalfAwayFromZero)
		}
		if err != nil {
			return nil, fmt.Errorf("item %d growth: %w", i+1, err)
		}
	}
	return out, nil
}

func checkPlan(p domain.Plan, months int) error {
	if err := forecast.CheckProjectionBounds(months, len(p.Items)); err != nil {
		return err
	}
	for i, item := range p.Items {
		if item.Kind != domain.PlanItemRecurring && item.Kind != domain.PlanItemOneTime {
			return fmt.Errorf("planning: item %d kind %q: %w", i+1, item.Kind, ErrInvalidAssumption)
		}
	}
	return nil
}

// MonthlyNetChecked returns what the monthly items come to in the first year.
func MonthlyNetChecked(p domain.Plan) (int64, error) {
	if err := checkPlan(p, 0); err != nil {
		return 0, err
	}
	var net int64
	for i, item := range p.Items {
		if item.Kind != domain.PlanItemRecurring {
			continue
		}
		var err error
		if net, err = money.Add(net, item.Amount); err != nil {
			return 0, fmt.Errorf("planning: monthly item %d: %w", i+1, err)
		}
	}
	return net, nil
}

// EvaluateChecked returns what a plan comes to. The amounts of a plan are in the household's currency
// already.
func EvaluateChecked(p domain.Plan) (Summary, error) {
	monthly, err := MonthlyNetChecked(p)
	if err != nil {
		return Summary{}, err
	}
	curve, err := ProjectChecked(p)
	if err != nil {
		return Summary{}, err
	}
	end := p.StartBalance
	if len(curve) > 0 {
		end = curve[len(curve)-1]
	}
	months, depletes := runwayFromCurve(p.StartBalance, curve)
	return Summary{EndBalance: end, MonthlyNet: monthly, RunwayMonths: months, Depletes: depletes}, nil
}
