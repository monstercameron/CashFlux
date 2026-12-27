// SPDX-License-Identifier: MIT

// Package runway bridges the household's recurring cash flows into the pure
// cashflow projection engine: it expands each domain.Recurring into the concrete
// dated events that fall within a horizon, then (optionally) runs the daily
// balance projection. This keeps the screen free of scheduling/FX logic — it asks
// "what's my cash runway?" and gets a deterministic answer.
//
// Amounts are integer minor units in the base currency (inflows positive, outflows
// negative, matching cashflow.Event). Pure Go, no platform dependencies; unit-
// tested on native Go.
package runway

import (
	"fmt"
	"math/bits"
	"time"

	"github.com/monstercameron/CashFlux/internal/cashflow"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// dayOffset returns the whole-day count from `from`'s calendar day to `t`'s, both
// taken as calendar dates (time-of-day and location ignored), so a same-day event
// is day 0 and tomorrow is day 1 regardless of clocks or DST.
func dayOffset(from, t time.Time) int {
	a := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, time.UTC)
	b := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	return int(b.Sub(a).Hours()) / 24
}

// Events expands recurring cash flows into the dated cashflow events that fall in
// the horizon [day 0, day days) starting at `from` (day 0 = from's date). Each
// recurring item is stepped forward from its NextDue by its cadence; an item whose
// NextDue is already in the past is fast-forwarded to its first occurrence on or
// after `from`. Every in-horizon occurrence becomes one Event at its day offset,
// with the amount converted to the base currency (sign preserved, so outflows stay
// negative). A non-positive horizon yields no events.
func Events(recs []domain.Recurring, from time.Time, days int, rates currency.Rates) ([]cashflow.Event, error) {
	return expandEvents(recs, from, days, rates, 0)
}

// EventsChecked expands a bounded recurring schedule and rejects an event count
// beyond cashflow's checked projection budget. Existing Events remains unchanged.
func EventsChecked(recs []domain.Recurring, from time.Time, days int, rates currency.Rates) ([]cashflow.Event, error) {
	if days > cashflow.MaxCheckedProjectionDays {
		return nil, fmt.Errorf("runway: horizon %d exceeds checked limit %d", days, cashflow.MaxCheckedProjectionDays)
	}
	return expandEvents(recs, from, days, rates, cashflow.MaxCheckedProjectionEvents)
}

func expandEvents(recs []domain.Recurring, from time.Time, days int, rates currency.Rates, maxEvents int) ([]cashflow.Event, error) {
	if days <= 0 {
		return nil, nil
	}
	var out []cashflow.Event
	for _, r := range recs {
		conv, err := rates.Convert(r.Amount, rates.Base)
		if err != nil {
			return nil, err
		}
		amt := conv.Amount
		occ := r.NextDue
		// Fast-forward a stale schedule up to the first occurrence on/after `from`.
		for dayOffset(from, occ) < 0 {
			occ = r.DueAfter(occ)
		}
		for {
			d := dayOffset(from, occ)
			if d >= days {
				break
			}
			if maxEvents > 0 && len(out) >= maxEvents {
				return nil, fmt.Errorf("runway: recurring event count exceeds checked limit %d", maxEvents)
			}
			if !r.MovedAway(occ) {
				out = append(out, cashflow.Event{Day: d, Amount: amt, Label: r.Label})
			}
			occ = r.DueAfter(occ)
		}
		for _, moved := range r.MovedIn(time.Time{}, from.AddDate(0, 0, days)) {
			if d := dayOffset(from, moved.Day); d >= 0 && d < days {
				out = append(out, cashflow.Event{Day: d, Amount: amt, Label: r.Label})
			}
		}
	}
	return out, nil
}

// Project expands recs and runs the daily cash-flow projection from startBal over
// `days` days with the given buffer — the full "cash runway" in one call, flagging
// the first day the balance would dip below buffer.
func Project(startBal int64, recs []domain.Recurring, from time.Time, days int, buffer int64, rates currency.Rates) (cashflow.Projection, error) {
	events, err := Events(recs, from, days, rates)
	if err != nil {
		return cashflow.Projection{}, err
	}
	return cashflow.DailyBalances(startBal, events, days, buffer), nil
}

// ProjectChecked applies the same recurring schedule as Project with checked
// event expansion and daily money arithmetic. It returns no partial result.
func ProjectChecked(startBal int64, recs []domain.Recurring, from time.Time, days int, buffer int64, rates currency.Rates) (cashflow.Projection, error) {
	events, err := EventsChecked(recs, from, days, rates)
	if err != nil {
		return cashflow.Projection{}, err
	}
	return cashflow.DailyBalancesChecked(startBal, events, days, buffer)
}

// DaysToNextInflow returns the day offset (from `from`) of the first scheduled
// inflow — a positive recurring event, typically the next paycheck — within `days`,
// or `days` itself when none is scheduled in the horizon. It is the denominator for
// a "safe to spend per day until your next income" daily allowance, so it's clamped
// to a minimum of 1 (an inflow today still spreads over one day, not zero).
func DaysToNextInflow(recs []domain.Recurring, from time.Time, days int, rates currency.Rates) (int, error) {
	events, err := Events(recs, from, days, rates)
	if err != nil {
		return 0, err
	}
	best := days
	for _, e := range events {
		if e.Amount > 0 && e.Day < best {
			best = e.Day
		}
	}
	return max(best, 1), nil
}

// ─── LF-6: how long the money lasts at the current burn ──────────────────────

// MaxBurnDays caps the reported runway. Ten years is far past the horizon of a
// cash-runway reading, and the cap exists so a household spending almost nothing
// gets "over 10 years" rather than a number in the tens of thousands that reads
// as a bug.
const MaxBurnDays = 3650

// DaysAtBurn reports how many days a liquid balance lasts at a given monthly
// burn rate, and whether the question has an answer at all.
//
// ok is false in the two cases where a number would mislead:
//
//   - burn <= 0. Spending nothing (or earning more than you spend within the
//     measured window) means the balance does not run down, and reporting 0 days
//     would say the exact opposite of what is true. "Not running down" is the
//     honest reading, and it is a different statement from any number of days.
//   - liquid < 0. An overdrawn balance has no runway to report; it has already
//     arrived. Zero days is arguably right but reads as a forecast rather than a
//     current fact, so the caller is made to say which.
//
// The month is taken as 30 days. Not 30.44: the input is a trailing average, its
// own error dwarfs the difference, and a round number keeps the figure legible
// as the estimate it is.
func DaysAtBurn(liquidMinor, monthlyBurnMinor int64) (int, bool) {
	if monthlyBurnMinor <= 0 || liquidMinor < 0 {
		return 0, false
	}
	// Exact floor(liquidMinor * 30 / monthlyBurnMinor), capped at MaxBurnDays.
	// Compare in 128-bit unsigned arithmetic so large balances never overflow
	// and exact multiples never lose a day through float64 rounding (ADR 0002 #2).
	hi, lo := bits.Mul64(uint64(liquidMinor), 30)
	capHi, capLo := bits.Mul64(uint64(monthlyBurnMinor), MaxBurnDays)
	if hi > capHi || (hi == capHi && lo >= capLo) {
		return MaxBurnDays, true
	}
	days, _ := bits.Div64(hi, lo, uint64(monthlyBurnMinor))
	return int(days), true // #nosec G115 -- the check above proves days < MaxBurnDays.
}

// MonthsAtBurn is DaysAtBurn expressed in whole months, for a headline that
// reads better in months than in three-digit days. Same honesty rules.
func MonthsAtBurn(liquidMinor, monthlyBurnMinor int64) (int, bool) {
	days, ok := DaysAtBurn(liquidMinor, monthlyBurnMinor)
	if !ok {
		return 0, false
	}
	return days / 30, true
}
