// SPDX-License-Identifier: MIT

package realizedrate

import (
	"math"
	"testing"
	"time"
)

var jan1 = time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)

// monthly builds n monthly postings of minor units each, starting at jan1.
func monthly(n int, minor int64) []Posting {
	out := make([]Posting, 0, n)
	for i := range n {
		out = append(out, Posting{Date: jan1.AddDate(0, i, 0), Minor: minor})
	}
	return out
}

func TestItMeasuresWhatWasActuallyPaid(t *testing.T) {
	// $10,000 balance, $10 a month for a year = $120 = 1.2%.
	now := jan1.AddDate(0, 11, 0)
	r := Measure(monthly(12, 1_000), 1_000_000, nil, now)
	if !r.Known {
		t.Fatal("expected a rate")
	}
	if math.Abs(r.AnnualPct-1.2) > 0.05 {
		t.Errorf("rate = %.3f%%, want about 1.2", r.AnnualPct)
	}
	if r.TotalMinor != 12_000 {
		t.Errorf("total = %d, want 12000 — the figure worth showing beside a percentage", r.TotalMinor)
	}
	if r.Postings != 12 {
		t.Errorf("postings = %d, want the evidence carried", r.Postings)
	}
}

// "We cannot tell" and "it paid nothing" would otherwise look identical, and the
// second is an accusation.
func TestThinEvidenceIsNotARateOfZero(t *testing.T) {
	now := jan1.AddDate(0, 6, 0)
	if r := Measure(monthly(2, 1_000), 1_000_000, nil, now); r.Known {
		t.Errorf("two postings produced a rate: %+v", r)
	}
	// Three postings, but only six weeks between the first and now.
	short := []Posting{
		{Date: jan1, Minor: 1_000},
		{Date: jan1.AddDate(0, 0, 20), Minor: 1_000},
		{Date: jan1.AddDate(0, 0, 40), Minor: 1_000},
	}
	if r := Measure(short, 1_000_000, nil, jan1.AddDate(0, 0, 42)); r.Known {
		t.Errorf("six weeks was annualised: %+v", r)
	}
	if r := Measure(monthly(12, 1_000), 0, nil, now); r.Known {
		t.Error("a rate was reported on money that was not there")
	}
	if r := Measure(nil, 1_000_000, nil, now); r.Known {
		t.Error("no postings produced a rate")
	}
}

// Interest that stopped three months ago is part of the story; measuring only up
// to the final payment would quietly hide an account that went quiet.
func TestASpanRunsToNowNotToTheLastPayment(t *testing.T) {
	postings := monthly(6, 1_000) // six months of interest, then silence
	stillPaying := Measure(postings, 1_000_000, nil, jan1.AddDate(0, 5, 0))
	wentQuiet := Measure(postings, 1_000_000, nil, jan1.AddDate(0, 11, 0))
	if !stillPaying.Known || !wentQuiet.Known {
		t.Fatal("expected both to be measurable")
	}
	if wentQuiet.AnnualPct >= stillPaying.AnnualPct {
		t.Errorf("an account that stopped paying reported %.2f%% against %.2f%% — the silence must count",
			wentQuiet.AnnualPct, stillPaying.AnnualPct)
	}
}

// A 5% account paying 4.6% is within the noise of when interest posts; a 5%
// account paying 1% is a different product from the one that was chosen.
func TestShortfallIsRelativeNotAFixedGap(t *testing.T) {
	now := jan1.AddDate(0, 11, 0)
	// Realized ~4.6% against a stated 5%: close enough.
	near := Measure(monthly(12, 3_833), 1_000_000, nil, now)
	if _, under := Shortfall(near, 5.0); under {
		t.Errorf("a %.2f%% account against a stated 5%% was called short", near.AnnualPct)
	}
	// Realized ~1.2% against a stated 5%: a different product.
	far := Measure(monthly(12, 1_000), 1_000_000, nil, now)
	gap, under := Shortfall(far, 5.0)
	if !under {
		t.Fatalf("a %.2f%% account against a stated 5%% was not flagged", far.AnnualPct)
	}
	if gap < 3.5 || gap > 4.0 {
		t.Errorf("gap = %.2f points, want about 3.8", gap)
	}
	// The relative rule must also catch a small stated rate that pays nearly
	// nothing — a fixed point-gap would stay silent here.
	tiny := Measure(monthly(12, 4), 1_000_000, nil, now) // ~0.005%
	if _, under := Shortfall(tiny, 0.5); !under {
		t.Errorf("a 0.5%% account paying %.4f%% was not flagged", tiny.AnnualPct)
	}
}

func TestNothingToCompareAgainstIsNotAPass(t *testing.T) {
	now := jan1.AddDate(0, 11, 0)
	r := Measure(monthly(12, 1_000), 1_000_000, nil, now)
	// A stated rate of zero (or none recorded) means there is no promise to
	// check, which is different from the account being fine.
	if gap, under := Shortfall(r, 0); under || gap != 0 {
		t.Errorf("compared against a rate nobody stated: %v, %v", gap, under)
	}
	if _, under := Shortfall(Result{}, 5); under {
		t.Error("an unmeasurable account was reported as under its rate")
	}
}

func TestPayingBetterThanPromisedIsNotAShortfall(t *testing.T) {
	now := jan1.AddDate(0, 11, 0)
	r := Measure(monthly(12, 5_000), 1_000_000, nil, now) // ~6%
	if _, under := Shortfall(r, 5.0); under {
		t.Errorf("an account paying %.2f%% against a stated 5%% was called short", r.AnnualPct)
	}
}

func TestPostingOrderDoesNotMatter(t *testing.T) {
	now := jan1.AddDate(0, 11, 0)
	forward := monthly(12, 1_000)
	backward := make([]Posting, len(forward))
	for i, p := range forward {
		backward[len(forward)-1-i] = p
	}
	a, b := Measure(forward, 1_000_000, nil, now), Measure(backward, 1_000_000, nil, now)
	if a != b {
		t.Errorf("order changed the answer: %+v vs %+v", a, b)
	}
}

func TestRefundsAreCountedAsMagnitudes(t *testing.T) {
	now := jan1.AddDate(0, 11, 0)
	ps := monthly(12, 1_000)
	ps[0].Minor = -1_000 // stored with the opposite sign
	r := Measure(ps, 1_000_000, nil, now)
	if r.TotalMinor != 12_000 {
		t.Errorf("total = %d, want 12000 — sign conventions are the caller's problem, not the rate's", r.TotalMinor)
	}
}

// Regulation DD, appendix A, part II, example 1: $1,500 for 15 days and $500 for 15 days is an
// average of $1,000. Here in four periods of 30 days, so that there are payments enough.
func TestTheBalanceIsTheAverageOfTheDays(t *testing.T) {
	day := func(n int) time.Time { return jan1.AddDate(0, 0, n) }
	var paid []Posting
	var moved []Change
	for i := range 4 {
		moved = append(moved, Change{day(30*i + 15), -100_000}, Change{day(30 * (i + 1)), 100_000})
		paid = append(paid, Posting{day(30 * (i + 1)), 525})
	}
	r := Measure(paid, 150_000, moved, day(120))
	// $21 on $1,000 for 120 days: 2.1% x 365/120.
	if want := 2.1 * 365 / 120; !r.Known || r.Days != 120 || math.Abs(r.AnnualPct-want) > 1e-9 {
		t.Errorf("%+v, want %v%% over 120 days", r, want)
	}
}

func TestMoneyThatArrivedTodayEarnedNothingYet(t *testing.T) {
	now := jan1.AddDate(0, 11, 0)
	before := Measure(monthly(12, 1_000), 1_000_000, nil, now)
	after := Measure(monthly(12, 1_000), 1_000_000, []Change{{now, 50_000_000}, {now.AddDate(0, 0, 3), 50_000_000}}, now)
	if before != after {
		t.Errorf("a deposit of today changed the rate of the past: %+v, was %+v", after, before)
	}
}

func TestADayBelowZeroCountsAsZero(t *testing.T) {
	// Overdrawn until the last day of March, then $10,000.
	paid := monthly(6, 1_000)
	in := Change{time.Date(2026, time.April, 1, 0, 0, 0, 0, time.UTC), 1_100_000}
	r := Measure(paid, -100_000, []Change{in}, paid[5].Date)
	// $60 on $10,000 for the 61 days up to June 1st.
	if want := 6_000.0 / (1_000_000 * 61) * 365 * 100; math.Abs(r.AnnualPct-want) > 1e-9 {
		t.Errorf("rate = %v, want %v", r.AnnualPct, want)
	}
	if r := Measure(paid, -100_000, nil, paid[5].Date); r.Known {
		t.Errorf("a rate on an overdrawn account: %+v", r)
	}
}

func TestAPaymentThatIsNotDueIsNotMissing(t *testing.T) {
	paid := monthly(4, 1_000) // the last on April 1st, 30 days apart
	last := paid[3].Date
	onTheDay := Measure(paid, 1_000_000, nil, last)
	if r := Measure(paid, 1_000_000, nil, last.AddDate(0, 0, 45)); r != onTheDay {
		t.Errorf("rate = %v before the next payment is late, want %v", r.AnnualPct, onTheDay.AnnualPct)
	}
	if r := Measure(paid, 1_000_000, nil, last.AddDate(0, 0, 46)); r.Days != onTheDay.Days+46 {
		t.Errorf("%d days once the payment is late, want %d", r.Days, onTheDay.Days+46)
	}
}

func TestWhatDoesNotFitIsNotKnown(t *testing.T) {
	now := jan1.AddDate(0, 11, 0)
	for _, minor := range []int64{math.MinInt64, math.MaxInt64} {
		if r := Measure(monthly(12, minor), 1_000_000, nil, now); r.Known {
			t.Errorf("payments of %d gave %+v", minor, r)
		}
	}
	if r := Measure(monthly(12, 1_000), 1_000_000, nil, jan1.AddDate(0, 1, 0)); r.Known {
		t.Errorf("payments of the future were counted: %+v", r)
	}
}
