// SPDX-License-Identifier: MIT

// Package retirement projects a long-horizon balance forward to a retirement
// date and then back down through the years it has to cover (FP-T1a, FP-T1b).
//
// `TypeRetirement` was only an account type — a label with no arithmetic behind
// it. The two questions people actually have about it are "how much will I have"
// and "how long will it last", and they are one arc: accumulation and
// decumulation share a balance, a return assumption and an inflation assumption,
// and answering them separately is how the two halves come to disagree.
//
// Four commitments run through everything here:
//
//   - REAL dollars are the headline. A nominal projection of $2.1M in 2056 is a
//     technically-correct number that means nothing to a person, because they
//     cannot price 2056 groceries. Every result carries both, and the real figure
//     is the one worth showing first.
//   - Annual granularity. Monthly compounding on a thirty-year horizon adds
//     precision that the inputs — a guessed return, a guessed inflation rate, a
//     contribution that will certainly change — cannot support. False precision
//     on a projection invites people to act on digits that are noise.
//   - It reports what it ASSUMED. A projection is arithmetic over guesses, and a
//     figure whose assumptions are invisible is a figure that gets believed.
//   - It refuses rather than guessing. No return assumption, no horizon, a
//     negative rate that makes the maths meaningless, an amount too large to
//     hold — each returns not-known rather than a number.
//
// Balances are whole minor units. Each year is rounded once and the rounded
// balance is carried on. formal/lean/CashFlux/Retirement.lean proves that a year
// counts as covered exactly when its spending was paid in full.
//
// Pure Go, no platform dependencies, table-tested.
package retirement

import (
	"math"

	"github.com/monstercameron/CashFlux/internal/money"
)

// MaxYears bounds every projection. A hundred and twenty years is past any human
// horizon, and the bound is what stops a zero-withdrawal drawdown from looping
// forever.
const MaxYears = 120

// Assumptions are the guesses a projection rests on. They are one struct so a
// caller cannot supply half of them, and so the result can echo them back.
type Assumptions struct {
	// ReturnPct is the expected nominal annual return, as a percent (7 = 7%).
	ReturnPct float64
	// InflationPct is the expected annual inflation, as a percent.
	InflationPct float64
}

// RealReturnPct is the return net of inflation, via the Fisher relation rather
// than a subtraction.
//
// (1+r)/(1+i)-1, not r-i. At 7% and 3% the difference is 3.88% versus 4.00% —
// small annually and roughly a 4% error in the final balance over thirty years,
// which is a whole year of contributions. The exact form costs one division.
func (a Assumptions) RealReturnPct() float64 {
	return ((1+a.ReturnPct/100)/(1+a.InflationPct/100) - 1) * 100 // float: a percentage to read, never applied to an amount
}

// Valid reports whether the assumptions can support a projection. A return at or
// below -100% is not a market outcome, it is an arithmetic hole.
func (a Assumptions) Valid() bool {
	return a.ReturnPct > -100 && a.InflationPct > -100
}

// path is what an amount is multiplied by in a year, for returns and for prices.
type path struct{ returns, prices money.Rate }

func (a Assumptions) path() (path, bool) {
	if !a.Valid() {
		return path{}, false
	}
	returns, errA := money.Growth(a.ReturnPct)
	prices, errB := money.Growth(a.InflationPct)
	return path{returns: returns, prices: prices}, errA == nil && errB == nil
}

// inYear is what an amount of today's money comes to after some years of inflation.
func (p path) inYear(today int64, years int) (int64, error) {
	factor, err := p.prices.Pow(years)
	if err != nil {
		return 0, err
	}
	return factor.Of(today, money.RoundHalfAwayFromZero)
}

// InToday converts a nominal amount `years` ahead into today's money under a.
// Reports ok=false when a is invalid or the conversion overflows.
func InToday(nominal int64, years int, a Assumptions) (int64, bool) {
	rates, ok := a.path()
	if !ok || years < 0 {
		return 0, false
	}
	real, err := rates.inToday(nominal, years)
	return real, err == nil
}

// inToday is what an amount of that year's money is worth in today's.
func (p path) inToday(nominal int64, years int) (int64, error) {
	factor, err := p.prices.Pow(years)
	if err != nil {
		return 0, err
	}
	one, err := factor.Pow(0)
	if err != nil {
		return 0, err
	}
	if factor, err = one.Div(factor); err != nil {
		return 0, err
	}
	return factor.Of(nominal, money.RoundHalfAwayFromZero)
}

// inTodayUp converts a nominal amount `years` ahead into today's money rounded UP, so holding the
// returned amount today never falls below nominal after `years` of inflation.
func (p path) inTodayUp(nominal int64, years int) (int64, error) {
	if years == 0 {
		return nominal, nil
	}
	factor, err := p.prices.Pow(years)
	if err != nil {
		return 0, err
	}
	one, err := factor.Pow(0)
	if err != nil {
		return 0, err
	}
	if factor, err = one.Div(factor); err != nil {
		return 0, err
	}
	return factor.Of(nominal, money.RoundCeiling)
}

// invGrow returns the smallest non-negative balance x whose grown balance after one year
// (p.returns.Of(x, RoundHalfAwayFromZero)) is at least req: ceil((2*req - 1) / (2*returns)).
func (p path) invGrow(req int64) (int64, error) {
	if req <= 0 {
		return 0, nil
	}
	half, err := money.NewRate(1, 2)
	if err != nil {
		return 0, err
	}
	invTwoR, err := half.Div(p.returns)
	if err != nil {
		return 0, err
	}
	if req <= math.MaxInt64/2 {
		return invTwoR.Of(2*req-1, money.RoundCeiling)
	}
	two, err := money.NewRate(2, 1)
	if err != nil {
		return 0, err
	}
	negOne, err := money.NewRate(-1, 1)
	if err != nil {
		return 0, err
	}
	reqRate, err := money.NewRate(req, 1)
	if err != nil {
		return 0, err
	}
	return reqRate.Mul(two).Add(negOne).Mul(invTwoR).Of(1, money.RoundCeiling)
}

// Year is one year of a projection.
type Year struct {
	// Index is years from the start (0 is today's balance, before any growth).
	Index int
	// NominalMinor is the balance in that year's own dollars.
	NominalMinor int64
	// RealMinor is the balance in TODAY's dollars — the figure a person can price.
	RealMinor int64
	// ContributedMinor / WithdrawnMinor are that year's flows, nominal.
	ContributedMinor, WithdrawnMinor int64
}

// Projection is an accumulation run.
type Projection struct {
	Years []Year
	// FinalNominalMinor / FinalRealMinor are the balance at the horizon.
	FinalNominalMinor, FinalRealMinor int64
	// ContributedMinor is everything paid in, nominal and undiscounted — the
	// number to set against the final balance to see what the market did versus
	// what the saver did.
	ContributedMinor int64
	// Assumptions echoes what this rests on, so a surface can state it without
	// holding the inputs itself.
	Assumptions Assumptions
	// Known is false when the inputs could not support a projection.
	Known bool
}

// GrowthMinor is the final balance minus everything paid in: what the returns
// contributed, as opposed to the saver. Nominal, because comparing a real
// balance against nominal contributions would flatter or punish it arbitrarily.
func (p Projection) GrowthMinor() int64 {
	return p.FinalNominalMinor - p.ContributedMinor - p.startMinor()
}

func (p Projection) startMinor() int64 {
	if len(p.Years) == 0 {
		return 0
	}
	return p.Years[0].NominalMinor
}

// Project grows a starting balance for `years`, adding annualContribution at the
// END of each year.
//
// End-of-year, not start: a contribution made through the year has, on average,
// been invested for about half of it, and crediting a full year's growth to
// money that arrived in December is the single most common way a retirement
// projection flatters itself. End-of-year is the conservative convention and the
// one most calculators use.
//
// Returns Known=false for a non-positive horizon or invalid assumptions —
// never a zero balance, which would read as "you will have nothing".
func Project(startMinor, annualContributionMinor int64, years int, a Assumptions) Projection {
	rates, ok := a.path()
	if years <= 0 || years > MaxYears || !ok {
		return Projection{Assumptions: a}
	}
	p := Projection{Assumptions: a, Known: true, Years: make([]Year, 0, years+1)}
	p.Years = append(p.Years, Year{NominalMinor: startMinor, RealMinor: startMinor})
	balance := startMinor
	for i := 1; i <= years; i++ {
		var err error
		if balance, err = rates.save(balance, annualContributionMinor); err != nil {
			return Projection{Assumptions: a}
		}
		real, err := rates.inToday(balance, i)
		if err != nil {
			return Projection{Assumptions: a}
		}
		if p.ContributedMinor, err = money.Add(p.ContributedMinor, annualContributionMinor); err != nil {
			return Projection{Assumptions: a}
		}
		p.Years = append(p.Years, Year{
			Index: i, NominalMinor: balance, RealMinor: real, ContributedMinor: annualContributionMinor,
		})
	}
	last := p.Years[len(p.Years)-1]
	p.FinalNominalMinor, p.FinalRealMinor = last.NominalMinor, last.RealMinor
	return p
}

// save is one year of saving: the balance grows, and then the year's contribution arrives.
func (p path) save(balance, contribution int64) (int64, error) {
	grown, err := p.returns.Of(balance, money.RoundHalfAwayFromZero)
	if err != nil {
		return 0, err
	}
	return money.Add(grown, contribution)
}

// Spending is a plan to live on a balance.
type Spending struct {
	// BalanceMinor is the balance on the day it starts, in the money of that day.
	BalanceMinor int64
	// AnnualMinor is a year's spending in TODAY's money.
	AnnualMinor int64
	// YearsUntil is how many years from today it starts. Prices rise in those years
	// too, so the first withdrawal is larger than AnnualMinor.
	YearsUntil int
	// HorizonYears is how many years the balance has to cover.
	HorizonYears int
}

// FirstYearMinor is the first year's withdrawal in the money of that year: what
// AnnualMinor buys today costs that much by then. ok is false when the
// assumptions cannot say or the amount is too large.
func (s Spending) FirstYearMinor(a Assumptions) (amount int64, ok bool) {
	rates, ok := a.path()
	if !ok || s.YearsUntil < 0 || s.YearsUntil > MaxYears {
		return 0, false
	}
	amount, err := rates.inYear(s.AnnualMinor, s.YearsUntil)
	return amount, err == nil
}

// Drawdown is a decumulation run: how long a nest egg lasts.
type Drawdown struct {
	// Years starts with the balance on the first day. RealMinor is in today's money
	// throughout, so it is discounted for the years before the start as well.
	Years []Year
	// LastsYears is how many whole years are paid for in full.
	LastsYears int
	// Depleted reports whether it ran out inside the horizon. When false, the
	// balance paid for the whole horizon — which is the GOOD outcome and must not
	// be confused with "we did not check".
	Depleted bool
	// EndingNominalMinor / EndingRealMinor are what is left at the horizon (zero
	// when depleted), in the money of that year and in today's.
	EndingNominalMinor, EndingRealMinor int64
	Assumptions                         Assumptions
	// Known is false when the inputs could not support a run.
	Known bool
}

// RunDrawdown spends a balance down, year by year, for at most the horizon.
//
// The withdrawal is inflation-INDEXED: someone withdrawing $60,000 today needs
// more than $60,000 in ten years to buy the same life. That holds for the years
// before retirement as much as for the years in it. Leaving them out compares a
// balance in the dollars of 2056 with spending in the dollars of today, and
// reports a nest egg lasting far longer than it does.
//
// Withdrawals come out at the START of the year, before growth. A year's spending
// is not available to compound through the year it is spent, and assuming
// otherwise is the mirror of the end-of-year contribution convention above.
//
// Known is false for spending below zero, a horizon or start outside
// the bounds, a negative balance, or assumptions that support no projection.
func RunDrawdown(s Spending, a Assumptions) Drawdown {
	refused := Drawdown{Assumptions: a}
	rates, ok := a.path()
	if !ok || s.HorizonYears <= 0 || s.HorizonYears > MaxYears || s.YearsUntil < 0 || s.YearsUntil > MaxYears ||
		s.AnnualMinor < 0 || s.BalanceMinor < 0 {
		return refused
	}
	d := Drawdown{Assumptions: a, Known: true, Years: make([]Year, 0, s.HorizonYears+1)}
	real, err := rates.inToday(s.BalanceMinor, s.YearsUntil)
	if err != nil {
		return refused
	}
	d.Years = append(d.Years, Year{NominalMinor: s.BalanceMinor, RealMinor: real})

	balance := s.BalanceMinor
	for i := 1; i <= s.HorizonYears; i++ {
		want, err := rates.inYear(s.AnnualMinor, s.YearsUntil+i-1)
		if err != nil {
			return refused
		}
		if balance < want {
			// The year takes what is left, not what was wanted, and does not count as
			// covered. With nothing left the year before was the last one.
			if balance > 0 || i == 1 {
				d.Years = append(d.Years, Year{Index: i, WithdrawnMinor: balance})
			}
			d.Depleted, d.LastsYears = true, i-1
			return d
		}
		if balance, err = rates.returns.Of(balance-want, money.RoundHalfAwayFromZero); err != nil {
			return refused
		}
		if real, err = rates.inToday(balance, s.YearsUntil+i); err != nil {
			return refused
		}
		d.Years = append(d.Years, Year{Index: i, NominalMinor: balance, RealMinor: real, WithdrawnMinor: want})
	}
	d.LastsYears = s.HorizonYears
	d.EndingNominalMinor, d.EndingRealMinor = balance, real
	return d
}

// DefaultSWRPct is the withdrawal rate the FIRE number defaults to.
//
// Four percent, from the Trinity study, which is a rule of thumb about a
// specific historical period and a specific portfolio — not a law. It is exposed
// as a constant and as a parameter precisely so a surface can say where the
// number came from rather than presenting it as arithmetic.
const DefaultSWRPct = 4.0

// FIRENumber is the nest egg that supports annualExpenses at the given safe
// withdrawal rate: expenses ÷ rate.
//
// Returns ok=false for a non-positive rate or expenses. A zero rate is a
// division by zero dressed as "never withdraw"; a zero expense figure means
// nobody has said what the life costs, and answering "you need nothing" would be
// a confident absurdity.
func FIRENumber(annualExpensesMinor int64, swrPct float64) (int64, bool) {
	if annualExpensesMinor <= 0 || swrPct <= 0 {
		return 0, false
	}
	rate, err := money.Percent(swrPct)
	if err != nil {
		return 0, false
	}
	whole, err := rate.Pow(0)
	if err != nil {
		return 0, false
	}
	if rate, err = whole.Div(rate); err != nil {
		return 0, false
	}
	target, err := rate.Of(annualExpensesMinor, money.RoundHalfAwayFromZero)
	return target, err == nil
}

// YearsToFI solves how many whole years of saving reach a target in TODAY's
// money, given a starting balance and an annual contribution.
//
// It follows the same path as Project: the balance grows at the nominal return,
// the contribution stays the amount that was entered, and the balance has to
// reach what the target costs in that year. So Project over that many years ends
// at the target or above it, and over one year less it does not. Growing at the
// real return instead would silently raise the contribution with inflation, and
// the two figures would disagree by years.
//
// ok=false when the target is unreachable on these inputs: no contribution and
// no growth, or growth that never closes the gap inside MaxYears. Reporting a
// large number instead would present "never" as "eventually".
func YearsToFI(startMinor, annualContributionMinor, targetMinor int64, a Assumptions) (int, bool) {
	rates, ok := a.path()
	if !ok || targetMinor <= 0 {
		return 0, false
	}
	if startMinor >= targetMinor {
		return 0, true
	}
	balance := startMinor
	for i := 1; i <= MaxYears; i++ {
		var err error
		if balance, err = rates.save(balance, annualContributionMinor); err != nil {
			return 0, false
		}
		target, err := rates.inYear(targetMinor, i)
		if err != nil {
			return 0, false
		}
		if balance >= target {
			return i, true
		}
	}
	return 0, false
}

// BalanceToLast returns the smallest starting balance that pays every year of spending in full for
// horizon years starting yearsUntil years from today under a, using the exact same annual rounding
// as RunDrawdown. nominal is in the money of the day spending starts; today is nominal converted to
// today's money rounded UP so that holding today covers nominal.
//
// formal/lean/CashFlux/GoalSharing.lean (minNestEgg_least) proves that RunDrawdown lasts all horizon
// years at nominal and runs out early at nominal-1.
func BalanceToLast(annualMinor int64, yearsUntil, horizon int, a Assumptions) (nominal, today int64, ok bool) {
	rates, valid := a.path()
	if !valid || annualMinor < 0 || yearsUntil < 0 || yearsUntil > MaxYears || horizon <= 0 || horizon > MaxYears {
		return 0, 0, false
	}
	if annualMinor == 0 {
		return 0, 0, true
	}
	var need int64
	for i := horizon - 1; i >= 0; i-- {
		want, err := rates.inYear(annualMinor, yearsUntil+i)
		if err != nil {
			return 0, 0, false
		}
		prev, err := rates.invGrow(need)
		if err != nil {
			return 0, 0, false
		}
		if need, err = money.Add(want, prev); err != nil {
			return 0, 0, false
		}
	}
	inToday, err := rates.inTodayUp(need, yearsUntil)
	if err != nil {
		return 0, 0, false
	}
	return need, inToday, true
}

// YearsToLast solves how many whole years of saving reach targetMinor in today's money and leave a
// nominal balance that pays all horizon years of annualSpendingMinor if retirement starts in that
// year. Checking BalanceToLast at the candidate year guarantees stopping in that year lasts even
// across 1-cent inflation-rounding differences.
func YearsToLast(startMinor, annualContributionMinor, annualSpendingMinor, targetMinor int64, horizon int, a Assumptions) (int, bool) {
	rates, ok := a.path()
	if !ok || annualSpendingMinor < 0 || targetMinor <= 0 || horizon <= 0 || horizon > MaxYears {
		return 0, false
	}
	egg0, _, ok := BalanceToLast(annualSpendingMinor, 0, horizon, a)
	if !ok {
		return 0, false
	}
	if startMinor >= targetMinor && startMinor >= egg0 {
		return 0, true
	}
	balance := startMinor
	for i := 1; i <= MaxYears; i++ {
		var err error
		if balance, err = rates.save(balance, annualContributionMinor); err != nil {
			return 0, false
		}
		target, err := rates.inYear(targetMinor, i)
		if err != nil {
			return 0, false
		}
		if balance < target {
			continue
		}
		egg, _, ok := BalanceToLast(annualSpendingMinor, i, horizon, a)
		if !ok {
			return 0, false
		}
		if balance >= egg {
			return i, true
		}
	}
	return 0, false
}
