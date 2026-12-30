// SPDX-License-Identifier: MIT

package milestones

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
)

func TestIsNew(t *testing.T) {
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.25})}
	worth := func(minor int64) Milestone {
		return Detect(Input{NetWorthMinor: minor, BaseCurrency: "USD"})[0]
	}
	streak := func(first, days int) Milestone {
		return Detect(Input{NoSpendDays: days, NoSpendSince: time.Date(2026, 6, first, 0, 0, 0, 0, time.UTC)})[0]
	}
	for name, c := range map[string]struct {
		win  Milestone
		seen []string
		want bool
	}{
		"the first step":                              {worth(26_000_00), nil, true},
		"the same step":                               {worth(26_000_00), []string{"worth:USD:2500000"}, false},
		"a lower step":                                {worth(15_000_00), []string{"worth:USD:2500000"}, false},
		"a higher step":                               {worth(60_000_00), []string{"worth:USD:2500000", "worth:USD:1000000"}, true},
		"a step that was higher in euros":             {worth(110_000_00), []string{"worth:USD:2500000", "worth:EUR:10000000"}, false},
		"a step that was lower in euros":              {worth(110_000_00), []string{"worth:USD:2500000", "worth:EUR:5000000"}, true},
		"the first step in another main currency":     {worth(110_000_00), []string{"worth:EUR:5000000"}, false},
		"a currency without a rate":                   {worth(110_000_00), []string{"worth:JPY:500000000"}, false},
		"a step beside a currency without a rate":     {worth(110_000_00), []string{"worth:JPY:500000000", "worth:USD:5000000"}, true},
		"a damaged key":                               {worth(26_000_00), []string{"worth:USD:much", "worth:"}, true},
		"the first streak":                            {streak(10, 8), nil, true},
		"the same streak":                             {streak(10, 8), []string{"unspent:2026-06-10:7"}, false},
		"the same streak goes on":                     {streak(10, 8), []string{"unspent:2026-06-10:3"}, true},
		"a purchase comes later for a day in between": {streak(14, 4), []string{"unspent:2026-06-10:7"}, false},
		"a purchase before it is deleted":             {streak(5, 13), []string{"unspent:2026-06-10:7"}, false},
		"the streak before":                           {streak(10, 3), []string{"unspent:2026-06-02:7"}, true},
		"the day of the streak is damaged":            {streak(10, 3), []string{"unspent:June:7"}, true},
		"another goal":                                {Milestone{Key: "reached:b", Kind: KindGoalReached}, []string{"reached:a"}, true},
		"the same goal":                               {Milestone{Key: "reached:a", Kind: KindGoalReached}, []string{"reached:a"}, false},
		"another month":                               {Milestone{Key: "kept:2026-06", Kind: KindKeptBudgets}, []string{"kept:2026-05"}, true},
	} {
		if got := IsNew(c.win, c.seen, rates); got != c.want {
			t.Errorf("%s: new is %v", name, got)
		}
	}
}
