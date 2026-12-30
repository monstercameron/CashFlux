// SPDX-License-Identifier: MIT

package budgeting

import (
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// monthParts is divided by the days of every month, so that parts of different months add up exactly.
const monthParts = 28 * 29 * 30 * 31 / 2

// PlanOf returns what a budget allows on the days from one to before another, in the main currency of the rates. Every month has the
// same part of a year, the days of a month have equal parts of that, and each day counts with the amount and the rhythm it had. It
// is worked out exactly and rounded once. So a month is the same in every month of a year and on every page, and a year has all of
// its amount, also when its twelve rounded months come to a little less or more.
func PlanOf(b domain.Budget, from, to time.Time, rates currency.Rates) (money.Money, error) {
	parts, err := planParts(b, from, to)
	if err != nil || len(parts) == 0 {
		return money.Zero(rates.Base), err
	}
	if len(parts) == 1 {
		return parts[0].in(rates)
	}
	var exact money.Rate
	for _, part := range parts {
		share, err := part.share(rates)
		if err != nil {
			return money.Money{}, err
		}
		limit, err := money.NewRate(part.limit.Amount, 1)
		if err != nil {
			return money.Money{}, err
		}
		exact = exact.Add(share.Mul(limit))
	}
	amount, err := exact.Of(1, money.RoundHalfAwayFromZero)
	if err != nil {
		return money.Money{}, fmt.Errorf("plan of budget %q: %w", b.ID, err)
	}
	return money.New(amount, rates.Base), nil
}

// planPart is an amount that a budget had for some days: so many monthParts of a month, at so many periods a year.
type planPart struct {
	limit   money.Money
	perYear int
	parts   int
}

// planParts returns the amounts a budget had on some days, those that follow each other with the same one together.
func planParts(b domain.Budget, from, to time.Time) ([]planPart, error) {
	if b.TrackingOnly {
		return nil, nil
	}
	var out []planPart
	for start := from; start.Before(to); {
		month := time.Date(start.Year(), start.Month(), 1, 0, 0, 0, 0, start.Location())
		next := month.AddDate(0, 1, 0)
		for _, span := range PlanLimitSpans(b, month, start, earliest(next, to)) {
			limit, err := BudgetBaseAt(b, span.LimitAt)
			if err != nil {
				return nil, fmt.Errorf("budget %q limit for %s: %w", b.ID, span.LimitAt.Format(time.DateOnly), err)
			}
			perYear, err := periodsPerYear(RhythmOn(b, span.LimitAt))
			if err != nil {
				return nil, fmt.Errorf("plan of budget %q: %w", b.ID, err)
			}
			parts := dateutil.DaysBetween(span.Start, span.End) * (monthParts / dateutil.DaysBetween(month, next))
			if last := len(out) - 1; last >= 0 && out[last].limit == limit && out[last].perYear == perYear {
				out[last].parts += parts
			} else {
				out = append(out, planPart{limit: limit, perYear: perYear, parts: parts})
			}
		}
		start = next
	}
	return out, nil
}

// in returns the part in the main currency, rounded once.
func (p planPart) in(rates currency.Rates) (money.Money, error) {
	if p.limit.Currency == "" || p.limit.Currency == rates.Base {
		p.limit.Currency = rates.Base
		return p.limit.MulDiv(int64(p.perYear)*int64(p.parts), 12*monthParts, money.RoundHalfAwayFromZero)
	}
	share, err := p.share(rates)
	if err != nil {
		return money.Money{}, err
	}
	amount, err := share.Of(p.limit.Amount, money.RoundHalfAwayFromZero)
	return money.New(amount, rates.Base), err
}

// share is what the amount is multiplied by to have the part in the main currency.
func (p planPart) share(rates currency.Rates) (money.Rate, error) {
	share, err := money.NewRate(int64(p.perYear)*int64(p.parts), 12*monthParts)
	if err != nil || p.limit.Currency == "" {
		return share, err
	}
	worth, err := rates.Worth(p.limit.Currency, rates.Base)
	return share.Mul(worth), err
}
