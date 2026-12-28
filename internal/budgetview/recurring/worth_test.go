// SPDX-License-Identifier: MIT

package recurring

import (
	"errors"
	"math"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestWorth(t *testing.T) {
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.1})}
	flow := func(amount int64, code string, cadence domain.RecurringCadence) domain.Recurring {
		return domain.Recurring{Amount: money.New(amount, code), Cadence: cadence}
	}
	const large = math.MaxInt64/12 + 1
	part, _ := money.MulDiv(large, 12, 26, money.RoundTowardZero)
	for name, tc := range map[string]struct {
		flows        []domain.Recurring
		month, check int64 // check is for one of 26 periods
	}{
		"nothing":                           {nil, 0, 0},
		"a month":                           {[]domain.Recurring{flow(1000, "USD", domain.CadenceMonthly)}, 1000, 461},
		"two years are rounded once":        {[]domain.Recurring{flow(5, "USD", domain.CadenceYearly), flow(5, "USD", domain.CadenceYearly)}, 1, 0},
		"a year is converted exactly":       {[]domain.Recurring{flow(100, "EUR", domain.CadenceYearly)}, 9, 4},
		"what is paid takes off":            {[]domain.Recurring{flow(1000, "USD", domain.CadenceMonthly), flow(-400, "USD", domain.CadenceMonthly)}, 600, 276},
		"a year that is too large a number": {[]domain.Recurring{flow(large, "USD", domain.CadenceMonthly)}, large, part},
	} {
		var total Worth
		for _, f := range tc.flows {
			one, err := WorthOf(f, rates)
			if err == nil {
				total, err = total.Add(one)
			}
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		}
		check, err := total.PerPeriod(26)
		if err != nil || total.PerMonth() != tc.month || check != tc.check {
			t.Errorf("%s: %d a month and %d every two weeks (%v), want %d and %d", name, total.PerMonth(), check, err, tc.month, tc.check)
		}
	}
	if _, err := WorthOf(flow(1, "XXX", domain.CadenceMonthly), rates); !errors.Is(err, currency.ErrUnknownRate) {
		t.Errorf("without an exchange rate: %v", err)
	}
	bill, err := WorthOf(flow(-1200, "USD", domain.CadenceYearly), rates)
	if err == nil {
		bill, err = bill.Abs()
	}
	if err != nil || bill.PerMonth() != 100 {
		t.Errorf("the size of a bill: %d (%v), want 100", bill.PerMonth(), err)
	}
	most, err := WorthOf(flow(math.MaxInt64, "USD", domain.CadenceMonthly), rates)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := most.Add(most); !errors.Is(err, money.ErrOverflow) {
		t.Errorf("a total that is too large: %v", err)
	}
}
