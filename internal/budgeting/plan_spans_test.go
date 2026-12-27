// SPDX-License-Identifier: MIT

package budgeting

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// A note of the same amount splits no month: its parts would round to another cent, and a change that counts from
// December on would change November.
func TestOnlyAnotherAmountSplitsAMonth(t *testing.T) {
	november, december := day(2026, time.November, 1), day(2026, time.December, 1)
	weekly := func(history map[string]int64) domain.Budget {
		return domain.Budget{ID: "food", Period: domain.PeriodWeekly, Limit: money.New(333_33, "USD"), LimitHistory: history}
	}
	cuts := func(history map[string]int64) (out []string) {
		for _, span := range PlanLimitSpans(weekly(history), november, november, december) {
			out = append(out, span.Start.Format(time.DateOnly))
		}
		return out
	}
	for name, c := range map[string]struct {
		history map[string]int64
		want    []string
	}{
		"the same amount":   {map[string]int64{"2026-11-01": 333_33, "2026-11-22": 333_33, "2026-12-06": 500_00}, []string{"2026-11-01"}},
		"another and back":  {map[string]int64{"2026-11-01": 333_33, "2026-11-08": 100_00, "2026-11-15": 333_33}, []string{"2026-11-01", "2026-11-08", "2026-11-15"}},
		"the same, another": {map[string]int64{"2026-11-01": 333_33, "2026-11-08": 333_33, "2026-11-15": 0}, []string{"2026-11-01", "2026-11-15"}},
	} {
		if got := cuts(c.history); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
	// The whole way: another amount from December on leaves November to the cent, for every amount.
	for amount := int64(1_00); amount < 400_00; amount += 37 {
		b := weekly(map[string]int64{"2026-09-06": amount})
		b.Limit.Amount = amount
		before, err := annualMonthPlan(b, 10, november, december, "USD", currency.Rates{Base: "USD"})
		if err != nil {
			t.Fatal(err)
		}
		next, err := LimitFrom(b, amount+5_00, december, time.Sunday, time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		next.LimitHistory["2026-11-29"] = amount // as a change of what had no history notes it
		if after, err := annualMonthPlan(next, 10, november, december, "USD", currency.Rates{Base: "USD"}); err != nil || after != before {
			t.Fatalf("November of %d a week was %v and is %v, %v", amount, before, after, err)
		}
	}
}
