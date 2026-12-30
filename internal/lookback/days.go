// SPDX-License-Identifier: MIT

package lookback

import (
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// FirstDay returns the calendar day of the oldest transaction on or before today, or zero when
// there is none. Reports and Studio share this anchor for spend-free days.
func FirstDay(all []domain.Transaction, today time.Time) time.Time {
	today = dateutil.CalendarDayUTC(today)
	var first time.Time
	for i := range all {
		if on := dateutil.CalendarDayUTC(all[i].Date); !on.After(today) && (first.IsZero() || on.Before(first)) {
			first = on
		}
	}
	return first
}

// Habits is on which days a household spends, and how much at a time.
type Habits struct {
	// Weekdays is what was spent on each day of the week, Sunday first.
	Weekdays [7]money.Money
	// Free is the number of days without a payment, from the first record to today.
	Free int
	// Count is the number of payments. Average is what one comes to, and Middle the one in the middle
	// by size, the smaller of two. Payments without an exchange rate are in none of the three.
	Count           int
	Average, Middle money.Money
	// NoRate lists the currencies, sorted, without an exchange rate.
	NoRate []string
}

// Habits looks at the payments of p. first is the day of the first record.
func (b *Book) Habits(p Period, first time.Time) (Habits, error) {
	out := Habits{Average: money.Zero(b.base), Middle: money.Zero(b.base)}
	for day := range out.Weekdays {
		out.Weekdays[day] = money.Zero(b.base)
	}
	total := money.Zero(b.base)
	var without map[string]bool
	paid := map[time.Time]bool{}
	var amounts []int64
	err := b.Visit(p, Out, func(entry Entry) error {
		if !entry.IsPayment() {
			return nil
		}
		day := dateutil.CalendarDayUTC(entry.Transaction.Date)
		paid[day] = true
		if entry.NoRate {
			if without == nil {
				without = map[string]bool{}
			}
			without[entry.Own.Currency] = true
			return nil
		}
		amount, err := entry.Amount()
		if err != nil {
			return err
		}
		if total, err = total.Add(amount); err != nil {
			return fmt.Errorf("lookback: total: %w", err)
		}
		amounts = append(amounts, amount.Amount)
		on := &out.Weekdays[day.Weekday()]
		if *on, err = on.Add(amount); err != nil {
			return fmt.Errorf("lookback: weekdays: %w", err)
		}
		return nil
	})
	if err != nil {
		return Habits{}, err
	}
	if len(without) > 0 {
		out.NoRate = slices.Sorted(maps.Keys(without))
	}
	seen := p.Until(b.today)
	if first = dateutil.CalendarDayUTC(first); seen.From.Before(first) {
		seen.From = first
	}
	out.Free = max(seen.Days(), 0) - len(paid)
	out.Count = len(amounts)
	if out.Count == 0 {
		return out, nil
	}
	if out.Average, err = total.MulDiv(1, int64(out.Count), money.RoundHalfAwayFromZero); err != nil {
		return Habits{}, fmt.Errorf("lookback: average: %w", err)
	}
	slices.Sort(amounts)
	out.Middle.Amount = amounts[(len(amounts)-1)/2]
	return out, nil
}
