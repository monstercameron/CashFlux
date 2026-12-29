// SPDX-License-Identifier: MIT

package budgeting

import (
	"cmp"
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
)

// RolloverPeriod is one chronological input period for a rollover calculation.
// Base is the ordinary standing limit in force for the period; Boost is any
// one-period adjustment (raise, cover, release, or bulk this-period change).
// Whole is what a whole period has, for one that counts only some of its days and
// has the Base for those. Without it Base is for a whole period.
// AtMost is how many times the plan of a whole period may be carried into this one. Zero is all of it.
type RolloverPeriod struct {
	Start          time.Time
	Base, Whole    money.Money
	Boost          money.Money
	Spend          money.Money
	PaidByTransfer money.Money
	AtMost         int
}

// RolloverPeriodState exposes every amount needed to explain one link in a
// rollover chain.
type RolloverPeriodState struct {
	Start        time.Time
	Base         money.Money
	Boost        money.Money
	CarryIn      money.Money
	EffectiveCap money.Money
	Spend        money.Money
	CarryOut     money.Money
}

// BuildRolloverChain computes carry as prior effective cap minus prior spend.
// Inputs must be in chronological order and use the same currency. A positive
// AtMost limits surplus carry-in to that many ordinary limits of a whole period
// (one-off Boosts adjust only their own period and never move the carry-in cap, and a
// period that another rhythm cut short lets in as much as a whole one); debt is
// retained. CarryOut always reports effective cap minus spend before next-period
// clamping, so the chain remains auditable.
func BuildRolloverChain(periods []RolloverPeriod) ([]RolloverPeriodState, error) {
	out := make([]RolloverPeriodState, 0, len(periods))
	var carry money.Money
	for i, period := range periods {
		if i > 0 && !period.Start.After(periods[i-1].Start) {
			return nil, fmt.Errorf("rollover period %d is not after the prior period", i)
		}
		if period.Base.Currency != period.Spend.Currency {
			return nil, fmt.Errorf("rollover period %s: %w", period.Start.Format("2006-01-02"), money.ErrCurrencyMismatch)
		}
		boost := period.Boost
		if boost.Currency == "" {
			if boost.Amount != 0 {
				return nil, fmt.Errorf("rollover period %s boost: %w", period.Start.Format("2006-01-02"), money.ErrCurrencyMismatch)
			}
			boost = money.Zero(period.Base.Currency)
		} else if boost.Currency != period.Base.Currency {
			return nil, fmt.Errorf("rollover period %s boost: %w", period.Start.Format("2006-01-02"), money.ErrCurrencyMismatch)
		}
		if i == 0 {
			carry = money.Zero(period.Base.Currency)
		} else if carry.Currency != period.Base.Currency {
			return nil, fmt.Errorf("rollover period %s currency changed from %s to %s", period.Start.Format("2006-01-02"), carry.Currency, period.Base.Currency)
		}
		if i > 0 && period.AtMost > 0 && carry.Amount > 0 {
			whole := cmp.Or(period.Whole, period.Base)
			ceiling, err := whole.Mul(int64(period.AtMost))
			if err == nil && whole.Currency != carry.Currency {
				err = money.ErrCurrencyMismatch
			}
			if err != nil {
				return nil, fmt.Errorf("rollover period %s carry-in ceiling: %w", period.Start.Format("2006-01-02"), err)
			}
			if carry.Amount > ceiling.Amount {
				carry = ceiling
			}
		}
		effective, err := period.Base.Add(boost)
		if err != nil {
			return nil, fmt.Errorf("rollover period %s period boost: %w", period.Start.Format("2006-01-02"), err)
		}
		effective, err = effective.Add(carry)
		if err != nil {
			return nil, fmt.Errorf("rollover period %s effective cap: %w", period.Start.Format("2006-01-02"), err)
		}
		remaining, err := effective.Sub(period.Spend)
		if err != nil {
			return nil, fmt.Errorf("rollover period %s carry-out: %w", period.Start.Format("2006-01-02"), err)
		}
		carryOut, err := PeriodLeft(remaining, period.PaidByTransfer)
		if err != nil {
			return nil, fmt.Errorf("rollover period %s carry-out: %w", period.Start.Format("2006-01-02"), err)
		}
		out = append(out, RolloverPeriodState{Start: period.Start, Base: period.Base, Boost: boost, CarryIn: carry, EffectiveCap: effective, Spend: period.Spend, CarryOut: carryOut})
		carry = carryOut
	}
	return out, nil
}
