// SPDX-License-Identifier: MIT

package emergencyfund

import (
	"errors"
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

var today = time.Date(2026, time.June, 15, 12, 0, 0, 0, time.UTC)

func usd(minor int64) money.Money { return money.New(minor, "USD") }

// household spends $400.00 on groceries and $200.00 on dining in each of the given months.
func household(months ...time.Month) Records {
	r := Records{
		Now:   today,
		Rates: currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.25})},
		Categories: []domain.Category{
			{ID: "rent", CategoryClass: domain.ClassFixed},
			{ID: "food", CategoryClass: domain.ClassFixed},
			{ID: "insurance", CategoryClass: domain.ClassNonMonthly},
			{ID: "dining", CategoryClass: domain.ClassFlex},
		},
	}
	return r.with(months, "food", usd(-40_000)).with(months, "dining", usd(-20_000))
}

func (r Records) with(months []time.Month, category string, amount money.Money) Records {
	for _, m := range months {
		r.Ledger = append(r.Ledger, domain.Transaction{
			ID: fmt.Sprint(category, len(r.Ledger)), CategoryID: category, Amount: amount, Date: time.Date(2026, m, 1, 0, 0, 0, 0, time.UTC),
		})
	}
	return r
}

func (r Records) bill(category string, amount money.Money, cadence domain.RecurringCadence) Records {
	r.Recurring = append(r.Recurring, domain.Recurring{ID: fmt.Sprint("bill", len(r.Recurring)), CategoryID: category, Amount: amount, Cadence: cadence})
	return r
}

func TestAnEssentialMonthCountsABillOnce(t *testing.T) {
	spring := []time.Month{time.March, time.April, time.May}
	paused := household(spring...).bill("rent", usd(-150_000), domain.CadenceMonthly)
	paused.Recurring[0].Paused = true
	split := household()
	split.Ledger = budgeting.NettedLedger{{ID: "s", CategoryID: "dining", Amount: usd(-60_000), Date: time.Date(2026, time.May, 1, 0, 0, 0, 0, time.UTC),
		Splits: []domain.CategorySplit{{CategoryID: "food", Amount: usd(-40_000)}, {CategoryID: "dining", Amount: usd(-20_000)}}}}
	hidden := household(spring...)
	for i := range hidden.Ledger {
		hidden.Ledger[i].ExcludeFromReports = true
	}
	cases := []struct {
		name         string
		records      Records
		bills, spent int64
	}{
		{"rent that is not booked", household(spring...).bill("rent", usd(-150_000), domain.CadenceMonthly), 150_000, 40_000},
		{"rent that is booked", household(spring...).with(spring, "rent", usd(-150_000)).bill("rent", usd(-150_000), domain.CadenceMonthly), 150_000, 40_000},
		{"more in the category than its bills", household(spring...).with(spring, "rent", usd(-165_000)).bill("rent", usd(-150_000), domain.CadenceMonthly), 150_000, 55_000},
		{"rent that went up", household(spring...).with(spring, "rent", usd(-150_000)).bill("rent", usd(-160_000), domain.CadenceMonthly), 160_000, 40_000},
		{"a weekly bill", household(spring...).with(spring, "food", usd(-43_333)).bill("food", usd(-10_000), domain.CadenceWeekly), 43_333, 40_000},
		{"a yearly bill paid in April", household(spring...).with([]time.Month{time.April}, "insurance", usd(-118_000)).bill("insurance", usd(-120_000), domain.CadenceYearly), 10_000, 40_000},
		{"a yearly bill and something else", household(spring...).with([]time.Month{time.April}, "insurance", usd(-9_000)).bill("insurance", usd(-120_000), domain.CadenceYearly), 10_000, 43_000},
		{"a bill without a category", household(spring...).with(spring, "rent", usd(-150_000)).bill("", usd(-150_000), domain.CadenceMonthly), 150_000, 40_000},
		{"a bill without a category and near amounts", household(spring...).with(spring, "rent", usd(-150_100)).bill("", usd(-150_000), domain.CadenceMonthly), 150_000, 190_100},
		{"a bill for dining", household(spring...).bill("dining", usd(-20_000), domain.CadenceMonthly), 20_000, 40_000},
		{"a paused bill", paused, 0, 40_000},
		{"money that comes in", household(spring...).bill("", usd(500_000), domain.CadenceMonthly), 0, 40_000},
		{"rent in euros", household(spring...).with(spring, "rent", money.New(-100_000, "EUR")).bill("rent", money.New(-100_000, "EUR"), domain.CadenceMonthly), 125_000, 40_000},
		{"records of one month", household(time.May), 0, 40_000},
		{"records of this month only", household(time.June).bill("rent", usd(-150_000), domain.CadenceMonthly), 150_000, 0},
		{"no records", Records{Now: today, Rates: currency.Rates{Base: "USD"}}, 0, 0},
		{"older months do not count", household(append([]time.Month{time.January, time.February}, spring...)...), 0, 40_000},
		{"half a cent goes up", household(time.April, time.May).with([]time.Month{time.May}, "food", usd(-1)), 0, 40_001},
		{"groceries in a split", split, 0, 40_000},
		{"three quarterly $20 bills", household(spring...).bill("rent", usd(-2000), domain.CadenceQuarterly).bill("rent", usd(-2000), domain.CadenceQuarterly).bill("rent", usd(-2000), domain.CadenceQuarterly), 2000, 40_000},
		{"left out of the reports", hidden, 0, 0},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Derive(tt.records)
			got.Months = 0 // TestAnEssentialMonthRestsOnWholeMonths
			if want := (Basis{FixedMonthlyMinor: tt.bills, EssentialSpendMonthlyMinor: tt.spent, Currency: "USD"}); err != nil || got != want {
				t.Errorf("got %+v, %v, want %+v", got, err, want)
			}
		})
	}
}

// The first month counts only when the records have it from its first day on: half a month of groceries is not
// what a month costs.
func TestAnEssentialMonthRestsOnWholeMonths(t *testing.T) {
	half := household(time.May)
	for i := range half.Ledger {
		half.Ledger[i].Date = time.Date(2026, time.April, 16, 0, 0, 0, 0, time.UTC)
	}
	both := half
	both.Ledger = append(both.Ledger[:len(both.Ledger):len(both.Ledger)], household(time.May).Ledger...)
	for name, tt := range map[string]struct {
		records Records
		spent   int64
		months  int
	}{
		"nothing on record":        {Records{Now: today, Rates: half.Rates}, 0, 0},
		"this month only":          {household(time.June), 0, 0},
		"half of April, no more":   {half, 0, 1},
		"half of April and May":    {both, 40_000, 1},
		"all of April and May":     {household(time.April, time.May), 40_000, 2},
		"four months, three count": {household(time.February, time.March, time.April, time.May), 40_000, 3},
	} {
		got, err := Derive(tt.records)
		if err != nil || got.EssentialSpendMonthlyMinor != tt.spent || got.Months != tt.months {
			t.Errorf("%s: %+v, %v, want %d over %d months", name, got, err, tt.spent, tt.months)
		}
	}
}

func TestAnEssentialMonthIsNeverTooSmallInSilence(t *testing.T) {
	may := []time.Month{time.May}
	pounds := money.New(-100_000, "GBP")
	huge := usd(-math.MaxInt64)
	for name, tt := range map[string]struct {
		records Records
		want    error
	}{
		"bill without a rate":      {household(may...).bill("rent", pounds, domain.CadenceMonthly), currency.ErrUnknownRate},
		"spending without a rate":  {household(may...).with(may, "rent", pounds), currency.ErrUnknownRate},
		"bills too large":          {household(may...).bill("", huge, domain.CadenceMonthly).bill("", huge, domain.CadenceMonthly), money.ErrOverflow},
		"spending too large":       {household(may...).with(may, "rent", huge).with(may, "rent", huge), money.ErrOverflow},
		"categories too large":     {household(may...).with(may, "rent", huge).with(may, "insurance", huge), money.ErrOverflow},
		"three months too large":   {household(time.March).with(may, "rent", usd(-1)).bill("rent", huge, domain.CadenceMonthly), money.ErrOverflow},
		"combined month too large": {household(may...).bill("rent", huge, domain.CadenceMonthly), money.ErrOverflow},
	} {
		if got, err := Derive(tt.records); !errors.Is(err, tt.want) || got != (Basis{}) {
			t.Errorf("%s: %+v, %v, want nothing and %v", name, got, err, tt.want)
		}
	}
}
