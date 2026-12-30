// SPDX-License-Identifier: MIT

package budgets_test

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The advice that income is late looks at what the budgets allow, with what was changed for this month only.
// It went on for ever, because it looked at the plan, which its own button does not change.
func TestTheIncomeAdviceEndsWithItsOwnButton(t *testing.T) {
	periods := []domain.Period{domain.PeriodMonthly, domain.PeriodWeekly, domain.PeriodBiweekly, domain.PeriodSemimonthly, domain.PeriodQuarterly}
	advised := map[string]int{}
	for seed := range uint64(150) {
		roll := rand.New(rand.NewPCG(seed, 4))
		var all []domain.Budget
		for i := range 2 + roll.IntN(4) {
			b := limit(fmt.Sprint("b", i), 20_000+roll.Int64N(130_000))
			b.Period = periods[roll.IntN(len(periods))]
			if b.Rollover = roll.IntN(3) == 0; b.Rollover {
				b.RolloverStart = date(time.February, 1)
			}
			if roll.IntN(5) == 0 {
				b.Limit.Currency = "EUR"
			}
			if roll.IntN(6) == 0 {
				b.Direction = domain.DirectionSave
			}
			if b.Period == domain.PeriodMonthly && roll.IntN(3) == 0 {
				b.PeriodBoosts = map[string]int64{"2026-03-01": roll.Int64N(40_000) - 10_000, "2026-02-01": 5_000}
				advised["raised"]++
			}
			all = append(all, b)
		}
		f, api := small(t, all...)
		savePrefs(t, f, `{"budgetIncomeMode":"fixed","monthlyIncomeMinor":500000,"budgetRolloverLeftover":false}`)
		f.Clock.Set(date(time.March, 16+roll.IntN(14)))
		found := late(page(t, api, budgets.View{}))
		if found == nil {
			advised["fits"]++
			continue
		}
		if found.Hundredths == 0 {
			advised["no change can"]++
			continue
		}
		advised["advised"]++
		adjust(t, api, found.Hundredths/2)
		if half := late(page(t, api, budgets.View{})); half == nil {
			t.Errorf("seed %d: half of the change of %d was enough", seed, found.Hundredths)
			continue
		} else if half.Hundredths != 0 {
			found = half
			adjust(t, api, found.Hundredths)
			if again := late(page(t, api, budgets.View{})); again != nil {
				t.Errorf("seed %d: a change of %d leaves the advice to change by %d", seed, found.Hundredths, again.Hundredths)
			}
		}
	}
	for _, kind := range []string{"advised", "fits", "no change can", "raised"} {
		if advised[kind] < 5 {
			t.Errorf("only %d households with %q", advised[kind], kind)
		}
	}
}

// A raise for this month only is part of what the budgets allow, so the advice counts it as well.
func TestTheIncomeAdviceCountsWhatWasRaised(t *testing.T) {
	food := limit("food", 300_000)
	food.PeriodBoosts = map[string]int64{"2026-03-01": 100_000}
	f, api := small(t, food)
	savePrefs(t, f, `{"budgetIncomeMode":"fixed","monthlyIncomeMinor":500000}`)
	if got := late(page(t, api, budgets.View{})); got == nil || got.Hundredths != -2500 || got.Amount != money.New(200_000, "USD") {
		t.Errorf("got %+v, want a change of 4,000.00 to 3,000.00", got)
	}
}

func late(p budgets.Page) *budgets.Concern {
	if i := slices.IndexFunc(p.Concerns, func(c budgets.Concern) bool { return c.Kind == budgets.IncomeLate }); i >= 0 {
		return &p.Concerns[i]
	}
	return nil
}

// adjust changes all amounts for this period only, as the form does.
func adjust(t *testing.T, api budgets.API, hundredths int) {
	t.Helper()
	ask := budgets.Adjustment{Hundredths: hundredths}
	preview, err := api.AdjustPreview(t.Context(), ask)
	if err != nil {
		t.Fatal(err)
	}
	ask.Stamps = preview.Stamps
	if _, err := api.AdjustAll(t.Context(), ask); err != nil {
		t.Fatal(err)
	}
}
