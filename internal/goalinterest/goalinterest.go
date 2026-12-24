// SPDX-License-Identifier: MIT

// Package goalinterest works out when a saving goal is reached when the balance grows: by the yield
// of the account it is in, or by a return the person expects. It is an estimate for a rate and a
// monthly amount that stay as they are.
//
// Interest is added once a month in whole minor units, as an account does. Without growth the
// result is the plain count of monthly amounts.
//
// Pure Go, no platform dependencies.
package goalinterest

import (
	"errors"
	"fmt"

	"github.com/monstercameron/CashFlux/internal/money"
)

// MaxMonths is how far a projection looks: a hundred years.
const MaxMonths = 1200

// ErrInvalid is returned for a negative monthly amount or a rate that takes money away.
var ErrInvalid = errors.New("goalinterest: invalid input")

// Projection is when a goal is reached and what brought it there. The balance is what was saved
// plus the interest, to the minor unit.
type Projection struct {
	// Reached is false when the target is not reached within MaxMonths. The other fields are zero
	// then.
	Reached bool
	// Months is how many months from the start the target is reached: 0 is in the first month. The
	// first amount is saved in the first month, so n amounts take n-1 months.
	Months int
	// Contributions is how many monthly amounts that takes.
	Contributions int
	// FinalMinor is the balance in that month, at or above the target.
	FinalMinor int64
	// ContributedMinor is what was there at the start plus every monthly amount.
	ContributedMinor int64
	// InterestMinor is what the growth added.
	InterestMinor int64
}

// Yield returns the interest of one month for a yield (APY) in percent. A yield is what a balance
// earns in a whole year with interest on interest (Regulation DD, Appendix A).
func Yield(apy float64) (money.Rate, error) {
	year, err := money.Growth(apy)
	if err != nil {
		return money.Rate{}, err
	}
	return ofMonth(year)
}

// Return returns the interest of one month for an expected yearly return in hundredths of a percent:
// 600 is 6%, and a balance is 6% larger after a year (docs/adr/0002-money.md, rule 13). A lender's
// rate is not one of these: it is a twelfth for each month.
func Return(bips int) (money.Rate, error) {
	if bips == 0 {
		return money.NewRate(0, 1)
	}
	part, err := money.NewRate(int64(bips), 10_000)
	if err != nil {
		return money.Rate{}, err
	}
	whole, err := money.NewRate(1, 1)
	if err != nil {
		return money.Rate{}, err
	}
	return ofMonth(whole.Add(part))
}

// ofMonth returns the interest of one month for what a year multiplies a balance by. A month grows by
// the twelfth root of that and not by a twelfth, so that twelve months make the year. money.Rate.Root
// cuts the root after 30 decimals.
func ofMonth(year money.Rate) (money.Rate, error) {
	month, err := year.Root(12)
	if err != nil {
		return money.Rate{}, err
	}
	less, err := money.NewRate(-1, 1)
	if err != nil {
		return money.Rate{}, err
	}
	return month.Add(less), nil
}

// Project saves monthlyMinor every month, the first time right away, and adds a month's interest
// between two amounts, until the balance reaches targetMinor. An error means that the amounts do not
// fit or the input makes no sense; nothing is known then.
// formal/lean/CashFlux/SavingGrowth.lean proves the figures.
func Project(currentMinor, monthlyMinor, targetMinor int64, growth money.Rate) (Projection, error) {
	if monthlyMinor < 0 || growth.Sign() < 0 {
		return Projection{}, ErrInvalid
	}
	p := Projection{FinalMinor: currentMinor, ContributedMinor: currentMinor}
	if currentMinor >= targetMinor {
		p.Reached = true
		return p, nil
	}
	for p.Months = 0; p.Months <= MaxMonths; p.Months++ {
		var interest int64
		var err error
		if p.Months > 0 {
			interest, err = growth.Of(max(p.FinalMinor, 0), money.RoundHalfAwayFromZero)
		}
		if err == nil {
			p.InterestMinor, err = money.Add(p.InterestMinor, interest)
		}
		if err == nil {
			p.ContributedMinor, err = money.Add(p.ContributedMinor, monthlyMinor)
		}
		if err == nil {
			p.FinalMinor, err = money.Add(p.ContributedMinor, p.InterestMinor)
		}
		if err != nil {
			return Projection{}, fmt.Errorf("goalinterest: month %d: %w", p.Months, err)
		}
		if monthlyMinor > 0 {
			p.Contributions++
		}
		if p.FinalMinor >= targetMinor {
			p.Reached = true
			return p, nil
		}
		if p.Months > 0 && monthlyMinor == 0 && interest == 0 {
			break // nothing moves any more
		}
	}
	return Projection{}, nil
}
