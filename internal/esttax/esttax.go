// SPDX-License-Identifier: MIT

// Package esttax estimates what somebody whose income arrives without tax taken out has to send
// during the year, and by when, by the rules of the United States.
//
// Two amounts avoid a penalty: most of the tax of this year, which is a guess until the year is over,
// and a share of last year's tax, which is a rule about a number that is final. The smaller one is enough.
// A quarter of it is due on each of four dates. The formulas are proved in
// formal/lean/CashFlux/Tax.lean.
package esttax

import (
	"errors"
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The rules, from section 6654(d) of the Internal Revenue Code and the instructions of Form 1040-ES.
const (
	// EnoughPercent is the share of this year's tax that avoids a penalty.
	EnoughPercent = 90
	// SafePercent is the share of last year's tax that avoids a penalty.
	SafePercent = 100
	// SafePercentHigh is that share for an income above HighIncome.
	SafePercentHigh = 110
	// HighIncome is $150,000 in cents.
	HighIncome = 15_000_000
	// HighIncomeSeparate is that limit for a married person who files a separate return.
	HighIncomeSeparate = 7_500_000

	firstYear = 2003
	// lastYear is the last year these rules were checked for against official IRS Form 1040-ES
	// instructions. Checked on 2026-12-27:
	//   - https://www.irs.gov/pub/irs-pdf/f1040es.pdf (still 2026 Form 1040-ES, Feb 12, 2026)
	//   - https://www.irs.gov/forms-pubs/about-form-1040-es (last reviewed Dec 9, 2026; 2027 draft not published)
	//   - https://www.irs.gov/pub/irs-pdf/p505.pdf (still 2026 Publication 505, Mar 31, 2026)
	//   - https://www.irs.gov/pub/irs-pdf/p509.pdf (2027 Publication 509, Nov 24, 2026: lists Jan 15, 2027
	//     as 2026's final payment and Apr 15, Jun 15, Sep 15, 2027 for 2027, without 2027's Jan 2028 date)
	// 2027 stays unknown here until 2027 Form 1040-ES is published.
	lastYear = 2026
	payments = 4
)

var (
	// ErrYear means that the rules of a year are not known, or that the year has not begun.
	ErrYear = errors.New("esttax: no rules for this year")
	// ErrRate means that a tax rate is not above 0% and below 100%.
	ErrRate = errors.New("esttax: the rate must be between 0% and 100%")
)

// Inputs is what an estimate rests on. Amounts are in minor units.
type Inputs struct {
	Year int
	// Net is the income without tax taken out less deductions, from January 1 through Today, or of
	// the whole year when it is over. A loss counts as no income.
	Net int64
	// Rate is the household's own rate, income tax and self-employment tax together.
	Rate money.Rate
	// LastTax is the tax of the year before. Nil means that it is not known, or that the return was
	// not for all 12 months, so that there is no safe amount. LastIncome decides about the share of
	// it. Nil counts as not high.
	LastTax, LastIncome *int64
	// Separate says that a married person files a separate return for Year.
	Separate bool
	// Sent is what was sent for Year so far.
	Sent  int64
	Today time.Time
}

// Estimate is what to send for a year.
type Estimate struct {
	// Tax is that of the whole year, if the rest of it is like the days so far.
	Tax int64
	// Safe is the amount that avoids a penalty whatever the year brings: SafePercent of last year's
	// tax. Nil means that last year's tax is not known.
	Safe        *int64
	SafePercent int
	// Target is what avoids a penalty: the smaller of EnoughPercent of Tax and Safe.
	Target int64
	// Payment is the next of the four dates, 1 to 4, and Due its day. After the last date it stays
	// the last.
	Payment int
	Due     time.Time
	// Now is what is left to send by Due. Negative means that more was sent.
	Now int64
}

// DueDates returns the days by which the four payments for a year have to be sent. The last is in
// January of the next year. A date on a weekend is a little later in fact.
func DueDates(year int) [payments]time.Time {
	day := func(year int, month time.Month) time.Time { return time.Date(year, month, 15, 0, 0, 0, 0, time.UTC) }
	return [payments]time.Time{day(year, time.April), day(year, time.June), day(year, time.September), day(year+1, time.January)}
}

// YearOf returns the year whose payment is due next: until January 15 it is the year before.
func YearOf(today time.Time) int {
	today = dateutil.CalendarDayUTC(today)
	if last := today.Year() - 1; !today.After(DueDates(last)[payments-1]) {
		return last
	}
	return today.Year()
}

// Window is the tax year that a report is about. Tax belongs to a calendar year, whatever months the
// report covers.
type Window struct {
	Year int
	// From is January 1, and To January 1 of the next year.
	From, To time.Time
	// Until is the day after the last one that counts: income dated after today is none yet.
	Until time.Time
}

// WindowFor returns the year of a report from one day up to, but without, another when it covers
// exactly one calendar year, and otherwise the year whose payment is due next.
func WindowFor(from, to, today time.Time) Window {
	year := from.Year()
	if from.YearDay() != 1 || !to.Equal(from.AddDate(1, 0, 0)) {
		year = YearOf(today)
	}
	first := time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC)
	out := Window{Year: year, From: first, To: first.AddDate(1, 0, 0)}
	out.Until = out.To
	if tomorrow := dateutil.CalendarDayUTC(today).AddDate(0, 0, 1); tomorrow.After(first) && tomorrow.Before(out.To) {
		out.Until = tomorrow
	}
	return out
}

// next returns the first of the four dates that has not passed, or the last one.
func next(year int, today time.Time) (int, time.Time) {
	dates := DueDates(year)
	for i, day := range dates {
		if !today.After(day) {
			return i + 1, day
		}
	}
	return payments, dates[payments-1]
}

// ForPercent is For with a rate as somebody wrote it: 30 is 30%.
func ForPercent(percent float64, in Inputs) (Estimate, error) { // float: as stored in the tax plan
	rate, err := money.Percent(percent)
	if err != nil {
		return Estimate{}, fmt.Errorf("%w: %w", ErrRate, err)
	}
	in.Rate = rate
	return For(in)
}

// For works out the estimate. The error is ErrYear, ErrRate, or an amount too large to work with.
func For(in Inputs) (Estimate, error) {
	today := dateutil.CalendarDayUTC(in.Today)
	if in.Year < firstYear || in.Year > lastYear || in.Year > today.Year() {
		return Estimate{}, fmt.Errorf("%w: %d", ErrYear, in.Year)
	}
	whole, err := money.NewRate(-1, 1)
	if err != nil {
		return Estimate{}, err
	}
	if in.Rate.Sign() <= 0 || in.Rate.Add(whole).Sign() >= 0 {
		return Estimate{}, ErrRate
	}
	var out Estimate
	if out.Tax, err = wholeYear(max(in.Net, 0), in.Rate, in.Year, today); err != nil {
		return Estimate{}, err
	}
	if out.Target, err = money.MulDiv(out.Tax, EnoughPercent, 100, money.RoundHalfAwayFromZero); err != nil {
		return Estimate{}, fmt.Errorf("esttax: enough: %w", err)
	}
	if in.LastTax != nil {
		out.SafePercent = SafePercent
		limit := int64(HighIncome)
		if in.Separate {
			limit = HighIncomeSeparate
		}
		if in.LastIncome != nil && *in.LastIncome > limit {
			out.SafePercent = SafePercentHigh
		}
		safe, err := money.MulDiv(*in.LastTax, int64(out.SafePercent), 100, money.RoundHalfAwayFromZero)
		if err != nil {
			return Estimate{}, fmt.Errorf("esttax: safe amount: %w", err)
		}
		out.Safe, out.Target = &safe, min(out.Target, safe)
	}
	out.Payment, out.Due = next(in.Year, today)
	out.Now, err = due(out.Target, out.Payment, in.Sent)
	return out, err
}

// due is what is left to send by one of the four dates.
func due(target int64, payment int, sent int64) (int64, error) {
	byThen, err := money.MulDiv(target, int64(payment), payments, money.RoundHalfAwayFromZero)
	if err != nil {
		return 0, fmt.Errorf("esttax: due: %w", err)
	}
	left, err := money.Sub(byThen, sent)
	if err != nil {
		return 0, fmt.Errorf("esttax: due: %w", err)
	}
	return left, nil
}

// wholeYear is the tax of the year, if its other days are like those through today. Days are used
// rather than quarters, so that the amount does not jump when a quarter ends.
func wholeYear(net int64, rate money.Rate, year int, today time.Time) (int64, error) {
	first := time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC)
	days := dateutil.DaysBetween(first, first.AddDate(1, 0, 0))
	passed := min(dateutil.DaysBetween(first, today)+1, days)
	scale, err := money.NewRate(int64(days), int64(passed))
	if err != nil {
		return 0, err
	}
	tax, err := rate.Mul(scale).Of(net, money.RoundHalfAwayFromZero)
	if err != nil {
		return 0, fmt.Errorf("esttax: tax of the year: %w", err)
	}
	return tax, nil
}
