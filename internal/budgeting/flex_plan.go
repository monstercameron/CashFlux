// SPDX-License-Identifier: MIT

package budgeting

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/money"
)

// FlexPlanKey is where a household keeps the amounts of its flex plan that differ from the usual one.
const FlexPlanKey = "cashflux:budgets:flex-months"

// flexMonth writes a month so that months sort by time.
const flexMonth = "2006-01"

// FlexPlan is what the flex method allows for everyday spending, month by month. A new amount never
// changes what the months before it had.
type FlexPlan struct {
	// Usual is the amount of a month from the last change on. It is kept in the settings of the household.
	Usual money.Money `json:"-"`
	// Before are the amounts of earlier times, the earliest first.
	Before []FlexBefore `json:"before,omitempty"`
	// Only are amounts for a single month, by month.
	Only map[string]money.Money `json:"only,omitempty"`
}

// FlexBefore is the usual amount of the months before one.
type FlexBefore struct {
	Month  string      `json:"month"`
	Amount money.Money `json:"amount"`
}

// ReadFlexPlan reads what is stored under FlexPlanKey, which may be nothing, beside the usual amount.
func ReadFlexPlan(raw string, usual money.Money) (FlexPlan, error) {
	var plan FlexPlan
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &plan); err != nil {
			return FlexPlan{}, fmt.Errorf("read the amounts for everyday spending by month: %w", err)
		}
	}
	plan.Usual = usual
	return plan, nil
}

// Stored returns what to keep under FlexPlanKey. It is empty when every month has the usual amount.
func (p FlexPlan) Stored() (string, error) {
	if len(p.Before) == 0 && len(p.Only) == 0 {
		return "", nil
	}
	raw, err := json.Marshal(p)
	return string(raw), err
}

// UsualIn returns the amount of the month of a day without what was set for that month only.
func (p FlexPlan) UsualIn(day time.Time) money.Money {
	month := day.Format(flexMonth)
	for _, before := range p.Before {
		if month < before.Month {
			return before.Amount
		}
	}
	return p.Usual
}

// In returns the amount of the month of a day.
func (p FlexPlan) In(day time.Time) money.Money {
	if only, ok := p.Only[day.Format(flexMonth)]; ok {
		return only
	}
	return p.UsualIn(day)
}

// With returns the plan with another amount for the month of a day: from that month on, or for it only.
// The months before it keep theirs. So does a later month that has an amount of its own.
func (p FlexPlan) With(day time.Time, amount money.Money, forGood bool) FlexPlan {
	month, usual := day.Format(flexMonth), p.UsualIn(day)
	only := maps.Clone(p.Only)
	delete(only, month)
	p.Only = only
	if !forGood {
		if amount != usual {
			if p.Only == nil {
				p.Only = make(map[string]money.Money)
			}
			p.Only[month] = amount
		}
		return p
	}
	last := ""
	kept := make([]FlexBefore, 0, len(p.Before)+1)
	for _, before := range p.Before {
		if before.Month <= month {
			kept, last = append(kept, before), before.Month
		}
	}
	if last != month && amount != usual {
		kept = append(kept, FlexBefore{Month: month, Amount: usual})
	}
	p.Before, p.Usual = slices.Clip(kept), amount
	return p
}

// Over adds up what a view of some days allows: of each month the part that its days in the view are
// of the month, rounded once, an exact half away from zero. amount is In or UsualIn. Amounts from before
// the household changed its currency are converted at the rates of today.
func (p FlexPlan) Over(start, end time.Time, amount func(time.Time) money.Money, rates currency.Rates) (money.Money, error) {
	total := money.Zero(rates.Base)
	start, end = dateutil.CalendarDayUTC(start), dateutil.CalendarDayUTC(end)
	for cursor := start; cursor.Before(end); {
		first := dateutil.MonthStart(cursor)
		next := dateutil.AddMonths(first, 1)
		until := next
		if until.After(end) {
			until = end
		}
		part, err := flexPart(amount(first), dateutil.DaysBetween(cursor, until), dateutil.DaysBetween(first, next), rates)
		if err == nil {
			total, err = total.Add(part)
		}
		if err != nil {
			return money.Money{}, fmt.Errorf("the amount for everyday spending in %s: %w", first.Format(flexMonth), err)
		}
		cursor = until
	}
	return total, nil
}

// flexPart returns some days of the amount of a month in the main currency, converted and divided exactly and rounded once.
func flexPart(monthly money.Money, days, ofMonth int, rates currency.Rates) (money.Money, error) {
	worth, err := rates.Worth(monthly.Currency, rates.Base)
	if err != nil {
		return money.Money{}, err
	}
	share, err := money.NewRate(int64(days), int64(ofMonth))
	if err != nil {
		return money.Money{}, err
	}
	part, err := share.Mul(worth).Of(monthly.Amount, money.RoundHalfAwayFromZero)
	return money.New(part, rates.Base), err
}
