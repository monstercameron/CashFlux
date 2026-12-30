// SPDX-License-Identifier: MIT

package budgets_test

import (
	"math/big"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// Households with budgets of every rhythm, in currencies with no, two and three decimals, of which some begin or get another amount
// within the year. A month of the year is the month of the page, a year has all of its amount, rounded once, and the months and
// the rest come to it. Worked out here with fractions, from what was drawn alone.
func TestTheYearIsItsMonthsAndTheRest(t *testing.T) {
	perYear := map[domain.Period]int64{domain.PeriodWeekly: 52, domain.PeriodBiweekly: 26, domain.PeriodSemimonthly: 24, domain.PeriodMonthly: 12, domain.PeriodQuarterly: 4, domain.PeriodYearly: 1}
	rhythms := []domain.Period{domain.PeriodWeekly, domain.PeriodBiweekly, domain.PeriodSemimonthly, domain.PeriodMonthly, domain.PeriodQuarterly, domain.PeriodYearly}
	rates := map[string][]string{"USD": {"1", "0.0067", "3.25"}, "JPY": {"149.31", "1", "487"}, "KWD": {"0.307", "0.00203", "1"}}
	codes := []string{"USD", "JPY", "KWD"}
	units := map[string]int64{"USD": 100, "JPY": 1, "KWD": 1000}
	rested := 0
	for seed := range uint64(60) {
		rnd := rand.New(rand.NewPCG(seed, 9))
		main := codes[seed%3]
		f := kerneltest.New(t)
		change(t, f, func(s *settings.Settings) {
			s.BaseCurrency, s.FXRates = main, map[string]money.Rate{}
			for i, code := range codes {
				if code != main {
					s.FXRates[code] = quote(t, rates[main][i])
				}
			}
		})
		months, years := [12]int64{}, int64(0)
		for i := range 1 + rnd.IntN(7) {
			id, at := string(rune('a'+i)), rnd.IntN(3)
			b := domain.Budget{ID: id, Name: id, CategoryID: id, OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: rhythms[rnd.IntN(6)], Limit: money.New(1+rnd.Int64N(90_000), codes[at])}
			first := 0
			if rnd.IntN(3) == 0 {
				first = rnd.IntN(360)
				b.EffectiveFrom = date(time.January, 1+first)
			}
			kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: id, Name: id, Kind: domain.KindExpense})
			kerneltest.Seed(t, f, kernel.Budgets, b)
			rate, _ := new(big.Rat).SetString(rates[main][at])
			year := new(big.Rat)
			for m := range 12 {
				from, to := date(time.January+time.Month(m), 1), date(time.February+time.Month(m), 1)
				days := max(0, min(dateutil.DaysBetween(from, to), dateutil.DaysBetween(date(time.January, 1+first), to)))
				share := big.NewRat(b.Limit.Amount*perYear[b.Period]*int64(days)*units[main], 12*int64(dateutil.DaysBetween(from, to))*units[codes[at]])
				share.Mul(share, rate)
				year.Add(year, share)
				months[m] += rounded(share)
			}
			years += rounded(year)
		}
		api := budgets.New(f.Kernel)
		year, err := api.Year(t.Context(), 2026, "")
		if err != nil {
			t.Fatal(err)
		}
		sum := year.Rest.Amount
		for m, month := range year.Months {
			sum += month.Planned.Amount
			if on := page(t, api, monthOf(time.January+time.Month(m))).Planned; month.Planned != money.New(months[m], main) || on.Amount != month.Planned || !on.Complete() {
				t.Fatalf("household %d in %s: %s has %v in the year and %v on its page, want %d", seed, main, time.January+time.Month(m), month.Planned, on, months[m])
			}
		}
		if year.Planned != money.New(years, main) || sum != years || year.Rest.Currency != main {
			t.Fatalf("household %d in %s: the year has %v, months and the rest of %v come to %d, want %d", seed, main, year.Planned, year.Rest, sum, years)
		}
		if !year.Rest.IsZero() {
			rested++
		}
	}
	if rested < 20 {
		t.Errorf("only %d households had a rest", rested)
	}
}

func quote(t *testing.T, text string) money.Rate {
	t.Helper()
	rate, err := currency.ParseQuote(text)
	if err != nil {
		t.Fatal(err)
	}
	return rate
}

// rounded is a number that is not negative as a whole one, a half upwards.
func rounded(x *big.Rat) int64 {
	twice := new(big.Int).Add(new(big.Int).Lsh(x.Num(), 1), x.Denom())
	return twice.Quo(twice, new(big.Int).Lsh(x.Denom(), 1)).Int64()
}

// All income is planned in July, with budgets for a week, a month and a year. So it is in each month after that, to the cent, and
// nobody hears that the plan is too big by two cents in August.
func TestAPlanForAllIncomeStaysOne(t *testing.T) {
	weekly, monthly, yearly := limit("food", 10_00), limit("fun", 50_00), limit("home", 1000_00)
	weekly.Period, yearly.Period = domain.PeriodWeekly, domain.PeriodYearly
	f, api := small(t, weekly, monthly, yearly)
	f.Clock.Set(date(time.July, 1))
	if _, err := api.SetMethod(t.Context(), budgets.ZeroBased); err != nil {
		t.Fatal(err)
	}
	if _, err := api.SetIncome(t.Context(), budgets.Income{Kind: budgets.FixedIncome, Fixed: page(t, api, monthOf(time.July)).Planned.Amount}); err != nil {
		t.Fatal(err)
	}
	for month := time.July; month <= time.December; month++ {
		if got := page(t, api, monthOf(month)); got.Unassigned == nil || !got.Unassigned.IsZero() || len(got.Concerns) > 0 {
			t.Errorf("%s leaves %v to plan, with %+v", month, got.Unassigned, got.Concerns)
		}
	}
	year, err := api.Year(t.Context(), 2026, "")
	if err != nil {
		t.Fatal(err)
	}
	if year.Budgets[2].Planned != usd(1000_00) || year.Planned != usd(2120_00) || year.Rest != usd(8) {
		t.Errorf("the year has %v and %v, and the rest is %v", year.Planned, year.Budgets[2].Planned, year.Rest)
	}
}
