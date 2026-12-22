// SPDX-License-Identifier: MIT

// Package realizedrate works out what an account ACTUALLY paid, from its own
// postings (EC-6).
//
// A rate you were promised and a rate you received are different facts, and only
// the second is evidence. A "high-yield" account whose posted interest works out
// at 0.4% is the single most common quiet loss in a household's finances,
// because the number on the marketing page is the one everybody remembers and
// nothing in the app ever checks it.
//
// # What this package will not do
//
// It does not decide which postings are interest. That is a judgement about the
// household's own categories, and a package that guessed — by payee text, or by
// assuming all income into a savings account is interest — would produce a
// confident annual percentage from a birthday cheque. The caller identifies the
// postings and says so in the copy; this package does the arithmetic and refuses
// when the arithmetic would not mean anything.
package realizedrate

import (
	"math/big"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/money"
)

// MinPostings is how many interest payments are needed before a rate can be
// worked out.
//
// Three. Two payments can be a stub period and a full one, or a correction
// following an error, and annualising either produces a headline number from an
// accident of timing.
const MinPostings = 3

// MinDays is the shortest span worth annualising.
//
// Ninety days. Below a quarter, one month's rounding is a large share of the
// total, and multiplying it by four to reach an annual figure multiplies the
// error with it.
const MinDays = 90

// ShortfallPct is how far under its stated rate an account must fall before it
// is worth saying.
//
// Twenty-five percent of the stated rate, rather than a fixed number of points:
// a 5% account paying 4.6% is within the noise of when interest posts, while a
// 5% account paying 1% is a different product from the one that was chosen. A
// fixed point-gap would shout about every high-rate account and stay silent
// about a 0.5% "savings" account paying 0.05%.
const ShortfallPct = 25.0

// Posting is one interest payment the caller has identified.
type Posting struct {
	Date  time.Time
	Minor int64 // magnitude
}

// Result is what the account actually paid.
type Result struct {
	// Known is false when there was not enough to work anything out. It is
	// reported rather than a rate of zero, because "we cannot tell" and "it paid
	// nothing" would otherwise look identical — and the second is an accusation.
	Known bool
	// AnnualPct is the realized rate, annualised from the observed span.
	AnnualPct float64
	// TotalMinor is what was actually paid over the span, which is the figure
	// worth showing next to the percentage: a rate is an abstraction and "$4.20 in
	// six months" is not.
	TotalMinor int64
	// Postings and Days are the evidence the rate rests on.
	Postings int
	Days     int
}

// Change is one movement of the account's balance: money in, money out, or interest.
type Change struct {
	Date  time.Time
	Minor int64
}

// Measure works out the realized annual rate: the interest paid, over the average daily balance it
// was paid on, for a year of 365 days. This is the relation Regulation DD uses for the yield earned
// (12 CFR 1030, appendix A, part II), without its compounding, because the rate on an account is
// the rate before compounding.
//
// openingMinor is the balance before the first of changes, and changes is everything that moved the
// balance since, the interest included, in any order. Payments and changes after now are ignored.
// Known is false when the account was empty all the time: there is no rate on money that was not
// there.
func Measure(postings []Posting, openingMinor int64, changes []Change, now time.Time) Result {
	var r Result
	today := dateutil.CalendarDayUTC(now)
	var first, last time.Time
	for _, p := range postings {
		day := dateutil.CalendarDayUTC(p.Date)
		if day.After(today) {
			continue
		}
		if r.Postings == 0 || day.Before(first) {
			first = day
		}
		if r.Postings == 0 || day.After(last) {
			last = day
		}
		r.Postings++
		amount, err := money.Abs(p.Minor)
		if err != nil {
			return Result{}
		}
		if r.TotalMinor, err = money.Add(r.TotalMinor, amount); err != nil {
			return Result{}
		}
	}
	if r.Postings < MinPostings {
		return Result{}
	}
	// A payment covers the period BEFORE it, so the span has to include the first
	// payment's own accrual period. Without it, twelve monthly payments look like
	// a year's interest earned in eleven months, and every account reads as
	// paying more than it does — 1.31% for what any reader would call 1.2%.
	//
	// The accrual period is taken as the average gap between postings, which is
	// what the account's own rhythm says it is.
	gaps := r.Postings - 1
	gap := (2*dateutil.DaysBetween(first, last) + gaps) / (2 * gaps)
	from := first.AddDate(0, 0, -gap)
	// The span ends with the last payment while the next one is not due: interest that is earned but
	// not yet paid is no shortfall. Interest that stopped is part of the story, so once a payment is
	// late by half its usual gap, the silence counts up to today.
	end := last
	if 2*dateutil.DaysBetween(last, today) > 3*gap {
		end = today
	}
	r.Days = dateutil.DaysBetween(from, end)
	if r.Days < MinDays {
		return Result{}
	}
	balances := dayBalances(openingMinor, changes, from, end)
	if balances.Sign() <= 0 {
		return Result{}
	}
	r.Known = true
	rate := new(big.Rat).SetFrac(new(big.Int).Mul(big.NewInt(r.TotalMinor), big.NewInt(365*100)), balances)
	r.AnnualPct, _ = rate.Float64()
	return r
}

// dayBalances adds up the balance at the end of every day from the day from up to, but without, the
// day end. A day below zero counts as zero, as in Regulation DD.
func dayBalances(openingMinor int64, changes []Change, from, end time.Time) *big.Int {
	changes = slices.Clone(changes)
	slices.SortStableFunc(changes, func(a, b Change) int { return a.Date.Compare(b.Date) })
	total, balance := new(big.Int), big.NewInt(openingMinor)
	day := from
	hold := func(until time.Time) {
		if days := dateutil.DaysBetween(day, until); days > 0 {
			if balance.Sign() > 0 {
				total.Add(total, new(big.Int).Mul(balance, big.NewInt(int64(days))))
			}
			day = until
		}
	}
	for _, c := range changes {
		when := dateutil.CalendarDayUTC(c.Date)
		if !when.Before(end) {
			break
		}
		hold(when)
		balance.Add(balance, big.NewInt(c.Minor))
	}
	hold(end)
	return total
}

// Shortfall compares what an account paid against what it was supposed to.
//
// statedPct is the rate on the account. A stated rate of zero or less means
// there is nothing to compare against — which is not the same as the account
// being fine, and is why this returns a second value rather than false.
func Shortfall(r Result, statedPct float64) (shortPct float64, under bool) {
	if !r.Known || statedPct <= 0 {
		return 0, false
	}
	gap := statedPct - r.AnnualPct
	if gap <= 0 {
		return 0, false // it paid what it said, or better
	}
	if gap/statedPct*100 < ShortfallPct {
		return 0, false // within the noise of when interest posts
	}
	return gap, true
}
