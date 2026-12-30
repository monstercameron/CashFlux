// SPDX-License-Identifier: MIT

package loans_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/loans"
)

func TestWhatInterestDoesToAPayment(t *testing.T) {
	for name, c := range map[string]struct {
		payment, includes, interest int64
		want                        loans.InterestTakes
	}{
		"a part":                      {1000, 0, 300, loans.TakesPart},
		"all of it":                   {1000, 0, 1000, loans.TakesPart},
		"nothing":                     {1000, 0, 0, loans.TakesNothing},
		"nothing, with the insurance": {1000, 200, 0, loans.TakesUnclear},
		"a part, with the insurance":  {1000, 200, 300, loans.TakesPart},
		"more than the payment":       {1000, 0, 1001, loans.TakesUnclear},
		"less than nothing":           {1000, 0, -1, loans.TakesUnclear},
	} {
		month := loans.Month{Payment: usd(c.payment), Includes: usd(c.includes), Interest: usd(c.interest)}
		if got := month.InterestTakes(); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	today := on(3, 5)
	if (loans.Month{Day: today}).Passed(today) || !(loans.Month{Day: on(3, 4)}).Passed(today) {
		t.Error("a payment has passed on the day after its day")
	}
}
