// SPDX-License-Identifier: MIT

package planning

import (
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

func cents(minor int64) *money.Money { return &money.Money{Amount: minor, Currency: "USD"} }

func TestOnlyMoreThanNothingIsTried(t *testing.T) {
	for _, amount := range []*money.Money{nil, cents(1)} {
		if err := CheckTried("price", amount); err != nil {
			t.Errorf("%v: %v", amount, err)
		}
	}
	for _, amount := range []*money.Money{cents(0), cents(-1)} {
		var invalid *kernel.InvalidError
		if err := CheckTried("price", amount); !errors.As(err, &invalid) || invalid.Problems[0].Field != "price" || invalid.Problems[0].Code != ProblemAmountZero {
			t.Errorf("%v: %v", amount, err)
		}
	}
}

func TestWhetherDebtsTakeAMonth(t *testing.T) {
	for name, c := range map[string]struct {
		pace       Pace
		pays, only bool
	}{
		"no debts":                 {Pace{Before: *cents(500)}, false, false},
		"a payment":                {Pace{Before: *cents(500), Debts: cents(600)}, true, true},
		"overspent without it too": {Pace{Before: *cents(-1), Debts: cents(600)}, true, false},
		"interest put back":        {Pace{Before: *cents(500), Debts: cents(-100)}, false, false},
	} {
		if c.pace.PaysDebts() != c.pays || c.pace.OnlyDebts() != c.only {
			t.Errorf("%s: pays %v, only %v", name, c.pace.PaysDebts(), c.pace.OnlyDebts())
		}
	}
}

func TestWhenAGoalHelpsToBuySomething(t *testing.T) {
	may, june := time.Date(2026, time.May, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, time.June, 1, 0, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		buy   Purchase
		month time.Time
		helps bool
	}{
		"it fits":                {Purchase{State: PurchaseFits, Month: may}, time.Time{}, false},
		"it fits later":          {Purchase{State: PurchaseLater, Month: may, By: june}, june, true},
		"never":                  {Purchase{State: PurchaseNever, Month: may}, may, true},
		"not now, and no months": {Purchase{State: PurchaseNotNow}, time.Time{}, true},
	} {
		if month, helps := c.buy.SaveBy(); helps != c.helps || !month.Equal(c.month) {
			t.Errorf("%s: %v, %v", name, month, helps)
		}
	}
}

func TestWhatWasKeptIsSuggestedWhileNothingIsAdded(t *testing.T) {
	kept := cents(12_000_00)
	for name, c := range map[string]struct {
		added *money.Money
		want  *money.Money
	}{"nobody said": {nil, kept}, "nothing": {cents(0), kept}, "something": {cents(1), nil}} {
		if got := (Retirement{KeptYear: kept, Used: Assumptions{Added: c.added}}).Suggested(); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
