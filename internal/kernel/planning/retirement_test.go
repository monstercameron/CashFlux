// SPDX-License-Identifier: MIT

package planning

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/retirement"
)

// nest is $100,000 for retirement, with prices and savings that stay as they are.
func nest(year *int, spent *money.Money) Assumptions {
	return Assumptions{Year: year, Added: some(usd(1000000)), Spent: spent, Return: some(0), Inflation: some(0)}
}

func pension(minor int64) domain.Account { return account("ira", domain.TypeRetirement, usd(minor)) }

func TestRetirement(t *testing.T) {
	_, api := setup(t, pension(10000000), account("chk", domain.TypeChecking, usd(500)))
	for name, c := range map[string]struct {
		try   Assumptions
		state RetirementState
		end   int64
		lasts int
		years int
		needs int64
		reach Reach
		in    int
	}{
		"no year":     {try: nest(nil, some(usd(2000000))), state: RetirementNoYear},
		"no spending": {try: nest(some(2036), nil), state: RetirementNoSpending, end: 20000000, years: 11},
		// At 0% return and 0% inflation, lasting 40 years takes 40x annual spending (more than 4% SWR's 25x).
		// $200,000 pay for $20,000 a year for ten years; lasting 40 years takes $800,000 (70 more years at $10k/yr -> 2096).
		"short":       {try: nest(some(2036), some(usd(2000000))), state: RetirementShort, end: 20000000, lasts: 10, years: 21, needs: 80000000, reach: ReachLater, in: 2096},
		"lasts":       {try: nest(some(2036), some(usd(500000))), state: RetirementLasts, end: 20000000, lasts: 40, years: 51, needs: 20000000, reach: ReachLater, in: 2036},
		"today":       {try: nest(some(2026), some(usd(250000))), state: RetirementLasts, end: 10000000, lasts: 40, years: 41, needs: 10000000, reach: ReachNow},
		"for nothing": {try: nest(some(2026), some(usd(0))), state: RetirementLasts, end: 10000000, lasts: 40, years: 41, reach: ReachNow},
		"never":       {try: Assumptions{Year: some(2027), Spent: some(usd(2000000)), Return: some(0), Inflation: some(0)}, state: RetirementShort, end: 10000000, lasts: 5, years: 7, needs: 80000000, reach: ReachNever},
	} {
		t.Run(name, func(t *testing.T) {
			got := must(api.Retirement(t.Context(), &c.try))(t)
			if got.State != c.state || got.Now.Amount != usd(10000000) || got.LastsYears != c.lasts || got.Reach != c.reach || got.ReachYear != c.in || !got.Differs {
				t.Errorf("%+v", got)
			}
			if c.years == 0 {
				return
			}
			if got.End != usd(c.end) || got.Horizon != 40 || !got.WorkEnds.Equal(day(3, 18).AddDate(*c.try.Year-2026, 0, 0)) || got.Years[0] != (DayAmount{day(3, 18), usd(10000000)}) {
				t.Errorf("%+v", got)
			}
			if len(got.Years) != c.years {
				t.Errorf("%d years", len(got.Years))
			}
			if then := got.Then; then.Now.Amount+then.Added.Amount+then.Growth.Amount != then.Total.Amount || then.Total != got.End || got.Step != usd(100000) {
				t.Errorf("%+v", then)
			}
			if c.try.Spent == nil {
				return
			}
			if got.Needed == nil || *got.Needed != usd(c.needs) || got.NeededShare != 400 || got.Futures == nil || got.Simulated == 0 || *got.Futures < 0 || *got.Futures > 100 {
				t.Errorf("%+v", got)
			}
		})
	}
}

// End, Years and Needed are in today's money, and Then is in that of the year. $100,000 at 5% and $10,000
// are $115,000 after a year and $130,750 after two, while prices rise by 2% and by 4.04%. In today's money
// that is $112,745.10 and $125,672.82. The parts of Then are rounded, and still add up.
func TestRetirementIsInTodaysMoney(t *testing.T) {
	_, api := setup(t, pension(10000000))
	got := must(api.Retirement(t.Context(), &Assumptions{Year: some(2028), Added: some(usd(1000000)), Spent: some(usd(456000)), Return: some(500), Inflation: some(200)}))(t)
	if got.End != usd(12600000) || got.Years[1].Amount != usd(11300000) || got.Years[2].Amount != got.End || *got.Then != (Then{Total: usd(13100000), Now: usd(10000000), Added: usd(2000000), Growth: usd(1100000)}) {
		t.Errorf("%v, %v, %+v", got.End, got.Years[:3], got.Then)
	}
	// $4,560 a year take $114,000. After one year there are more dollars than that, but they buy less.
	if *got.Needed != usd(11400000) || got.Reach != ReachLater || got.ReachYear != 2028 {
		t.Errorf("%v, %s %d", got.Needed, got.Reach, got.ReachYear)
	}
}

func TestRetirementWithLittleToSay(t *testing.T) {
	left := pension(100)
	left.Archived = true
	_, api := setup(t, left, account("chk", domain.TypeChecking, usd(500)))
	if got := must(api.Retirement(t.Context(), nil))(t); got.State != RetirementNoAccount || !got.CanEdit || got.Used.Year != nil {
		t.Errorf("%+v", got)
	}
	abroad := account("sipp", domain.TypeRetirement, money.New(5, "GBP"))
	_, api = setup(t, pension(100), abroad)
	try := nest(some(2030), some(usd(5)))
	if got := must(api.Retirement(t.Context(), &try))(t); got.State != RetirementNoRate || !slices.Equal(got.Now.Missing, []string{"GBP"}) || got.Years != nil {
		t.Errorf("%+v", got)
	}
}

func TestSavingTheAssumptions(t *testing.T) {
	f, api := setup(t, pension(10000000))
	got := must(api.Retirement(t.Context(), nil))(t)
	if got.State != RetirementNoYear || got.Differs || got.CountsFromToday || *got.Used.Added != usd(0) || *got.Used.Return != 700 || *got.Used.Inflation != 300 || got.Used.Spent != nil {
		t.Errorf("%+v", got)
	}
	wanted := Assumptions{Stamp: got.Used.Stamp, Year: some(2051), Added: some(usd(960000)), Spent: some(usd(0)), Return: some(0), Inflation: some(250)}
	if _, err := api.SetRetirement(t.Context(), wanted); err != nil {
		t.Fatal(err)
	}
	if _, err := api.SetRetirement(t.Context(), wanted); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("an old stamp: %v", err)
	}
	got = must(api.Retirement(t.Context(), nil))(t)
	wanted.Stamp = got.Saved.Stamp
	if !got.Used.same(wanted) || got.State != RetirementLasts || got.Differs {
		t.Errorf("%+v", got)
	}
	if year := must(api.Year(t.Context(), ""))(t); year.Inflation != 250 {
		t.Errorf("the year has %d", year.Inflation)
	}
	// Leaving everything out puts back what is assumed when nobody has said.
	if _, err := api.SetRetirement(t.Context(), Assumptions{Stamp: got.Saved.Stamp}); err != nil {
		t.Fatal(err)
	}
	if got = must(api.Retirement(t.Context(), nil))(t); got.Used.Year != nil || got.Used.Spent != nil || *got.Used.Return != 700 || *got.Used.Inflation != 300 {
		t.Errorf("%+v", got)
	}
	f.Identity.Become(domain.RoleViewer)
	if _, err := api.SetRetirement(t.Context(), got.Saved); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("a viewer: %v", err)
	}
}

// Decimals that a form does not show stay when it is saved, and an old plan counts from today.
func TestOldAssumptions(t *testing.T) {
	f, api := setup(t, pension(10000000))
	value(t, f, kernel.SettingValues, retirement.PlanKey, `{"years":10,"contribution":5,"spend":7,"returnPct":4.567}`)
	value(t, f, kernel.SettingValues, inflationKey, "2.125")
	got := must(api.Retirement(t.Context(), nil))(t)
	if !got.CountsFromToday || *got.Used.Year != 2036 || *got.Used.Return != 457 || *got.Used.Inflation != 213 {
		t.Errorf("%+v", got)
	}
	if _, err := api.SetRetirement(t.Context(), got.Saved); err != nil {
		t.Fatal(err)
	}
	stored, err := kernel.Query(t.Context(), f.Kernel, readAssumptions)
	if err != nil || stored.plan.Year != 2036 || stored.plan.Growth() != 4.567 || stored.prices != 2.125 {
		t.Errorf("%+v, %v", stored, err)
	}
	// The saved year may have passed.
	f.Clock.Set(time.Date(2040, 5, 1, 12, 0, 0, 0, time.UTC))
	got = must(api.Retirement(t.Context(), nil))(t)
	if _, err := api.SetRetirement(t.Context(), got.Saved); err != nil || !got.WorkEnds.Equal(got.Today) {
		t.Errorf("%v, %+v", err, got)
	}
	f.Unreadable("the assumptions are not an object")
	value(t, f, kernel.SettingValues, retirement.PlanKey, `7`)
	// The page has the usual assumptions then, and whoever saves the form has their own again.
	got = must(api.Retirement(t.Context(), nil))(t)
	if got.Saved.Year != nil {
		t.Errorf("assumptions from what nobody can read: %+v", got.Saved)
	}
	if _, err := api.SetRetirement(t.Context(), got.Saved); err != nil {
		t.Errorf("the form cannot be saved over them: %v", err)
	}
}

func TestRetirementProblems(t *testing.T) {
	_, api := setup(t, pension(10000000))
	for name, c := range map[string]struct {
		try         Assumptions
		field, code string
	}{
		"past":      {Assumptions{Year: some(2025)}, "year", ProblemYear},
		"far":       {Assumptions{Year: some(2127)}, "year", ProblemYear},
		"negative":  {Assumptions{Added: some(usd(-1))}, "added", ProblemAmount},
		"euros":     {Assumptions{Spent: some(money.New(1, "EUR"))}, "spent", ProblemCurrency},
		"return":    {Assumptions{Return: some(-10000)}, "return", ProblemPercent},
		"inflation": {Assumptions{Inflation: some(10001)}, "inflation", ProblemPercent},
		"too large": {Assumptions{Year: some(2126), Added: some(usd(1 << 60))}, "added", ProblemTooLarge},
	} {
		_, err := api.Retirement(t.Context(), &c.try)
		t.Run(name, func(t *testing.T) { refused(t, err, c.field, c.code) })
	}
}

func TestRetirementLikelyRange(t *testing.T) {
	_, api := setup(t, pension(100000000))
	try := Assumptions{Year: some(2036), Added: some(usd(1000000)), Spent: some(usd(4000000)), Return: some(700), Inflation: some(300)}
	first := must(api.Retirement(t.Context(), &try))(t)
	again := must(api.Retirement(t.Context(), &try))(t)
	if len(first.Likely) != len(first.Years) {
		t.Fatalf("likely len = %d, want len(Years) = %d", len(first.Likely), len(first.Years))
	}
	if first.Likely[0] != (Range{From: first.Years[0].Amount, To: first.Years[0].Amount}) {
		t.Errorf("likely[0] = %+v, want exact today amount %+v", first.Likely[0], first.Years[0].Amount)
	}
	spread := false
	for i, r := range first.Likely {
		if r != again.Likely[i] {
			t.Fatalf("year %d not deterministic: %+v vs %+v", i, r, again.Likely[i])
		}
		if r.From.Amount > r.To.Amount {
			t.Fatalf("year %d inverted range: %+v", i, r)
		}
		if i > 0 && (r.From.Amount%first.Step.Amount != 0 || r.To.Amount%first.Step.Amount != 0) {
			t.Errorf("year %d not rounded to step %v: %+v", i, first.Step, r)
		}
		if i > 10 && r.From.Amount < r.To.Amount {
			spread = true
		}
	}
	if !spread {
		t.Error("expected simulated years after retirement to show a non-zero likely range")
	}

	// Without spending there is no simulation and no likely range.
	noSpend := nest(some(2036), nil)
	without := must(api.Retirement(t.Context(), &noSpend))(t)
	if without.Likely != nil {
		t.Errorf("expected nil Likely without spending, got len %d", len(without.Likely))
	}
}

func TestRetirementOmitsSaturatedLikelyBand(t *testing.T) {
	// With an extreme balance (e.g. a very weak currency) and high return over 40 drawdown years,
	// upper-tail Monte Carlo runs saturate at math.MaxInt64. Retirement must omit the Likely band
	// rather than plotting a fake inflation-shrinking ceiling (or wrapping negative on amd64).
	_, api := setup(t, pension(money.MaxMinor))
	try := Assumptions{
		Year:      some(2066),
		Added:     some(usd(0)),
		Spent:     some(usd(100_00)),
		Return:    some(1500), // 15%
		Inflation: some(300),  // 3%
	}
	got := must(api.Retirement(t.Context(), &try))(t)
	if got.Likely != nil {
		t.Fatalf("expected nil Likely when upper Monte Carlo band saturates int64, got %d points (last=%+v)", len(got.Likely), got.Likely[len(got.Likely)-1])
	}
}
