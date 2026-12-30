// SPDX-License-Identifier: MIT

package randomtest

import (
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// TestRandomWeeksKeepWhatIsPast takes the households of TestRandomBudgetStepsKeepWhatIsPast through the same steps, and
// between them changes the first day of the week and the payday: once, several times, there and back, and with Undo. No
// figure of a month before this one changes, nothing that was added to a period is lost, and all pages still agree.
//
// CASHFLUX_BUDGETS_SEED and CASHFLUX_BUDGETS_SEEDS work as in TestRandomHouseholdsAddUp.
func TestRandomWeeksKeepWhatIsPast(t *testing.T) {
	seen := map[string]int{}
	const usual = 145 // The households from here on do all that is asked for below.
	first, count := stepSeeds(usual, 16)
	for seed := first; seed < first+count && !t.Failed(); seed++ {
		t.Run(fmt.Sprint("seed=", seed), func(t *testing.T) {
			h := newStepHome(t, seed, seen)
			h.settings = settings.NewWithHost(h.f.Kernel, struct{ settings.Host }{})
			h.run()
		})
	}
	for _, what := range []string{"step: weeks", "step: weeks there and back", "step: weeks undone", "a period that was cut", "step: cover", "step: rhythm"} {
		if !t.Failed() && first == usual && count >= 16 && seen[what] == 0 {
			t.Errorf("no household had: %s", what)
		}
	}
	t.Log(seen)
}

// setWeeks changes the first day of the week or the payday, and says what it was.
func (h *stepHome) setWeeks(week time.Weekday, payday time.Time) kernel.Receipt {
	h.t.Helper()
	names := map[time.Weekday]settings.WeekStart{time.Sunday: settings.WeekSunday, time.Monday: settings.WeekMonday, time.Saturday: settings.WeekSaturday}
	receipt := kernel.Receipt{}
	if week != h.week {
		receipt = h.must(h.settings.SetWeekStart(h.t.Context(), names[week]))
	} else {
		receipt = h.must(h.settings.SetPayday(h.t.Context(), payday))
	}
	h.week, h.payday = week, payday
	return receipt
}

// otherWeeks lets the weeks begin on another day, or gives the household another payday.
func (h *stepHome) otherWeeks() {
	h.t.Helper()
	was, payday, records, before := h.week, h.payday, h.storedBudgets(), h.past(time.December)
	until, added := h.finishedWith(), h.addedUp()
	next, pay := was, payday
	if h.random.IntN(2) == 0 {
		for next == was {
			next = []time.Weekday{time.Sunday, time.Monday, time.Saturday}[h.random.IntN(3)]
		}
	} else {
		pay = h.today.AddDate(0, 0, -h.random.IntN(28))
	}
	h.seen["step: weeks"]++
	h.last += fmt.Sprintf("\n- weeks begin on %s, payday %s", next, day(pay))
	receipt := h.setWeeks(next, pay)
	h.samePast("other weeks", before, h.past(time.December), until)
	if h.t.Failed() {
		h.t.Logf("the budgets were\n%s\nand are\n%s", records, h.storedBudgets())
	}
	if is := h.addedUp(); fmt.Sprint(is) != fmt.Sprint(added) {
		h.fail("for single periods there was %v, and now %v", added, is)
	}
	for _, b := range h.budgets() {
		if len(b.GridHistory) > 1 {
			h.seen["a period that was cut"]++
		}
	}
	switch h.random.IntN(3) {
	case 0:
		h.seen["step: weeks undone"]++
		h.last += ", and that was undone"
		h.must(h.f.Undo(h.t.Context(), receipt))
		if h.week, h.payday = was, payday; h.storedBudgets() != records {
			h.fail("the budgets were\n%s\nand after Undo they are\n%s", records, h.storedBudgets())
		}
	case 1:
		h.seen["step: weeks there and back"]++
		h.last += ", and back"
		h.setWeeks(was, payday)
		h.samePast("weeks there and back", before, h.past(time.December), until)
	}
}

// finishedWith returns the month up to which nothing may change with other weeks: December, or November while a period
// that began in it still runs.
func (h *stepHome) finishedWith() time.Month {
	h.t.Helper()
	for _, b := range h.budgets() {
		if rhythm := budgeting.RhythmOn(b, h.today); rhythm != domain.PeriodWeekly && rhythm != domain.PeriodBiweekly {
			continue
		}
		if start, _ := budgeting.RangeOn(b, h.today, h.week, h.payday); start.Before(in2026(time.December, 1)) {
			return time.November
		}
	}
	return time.December
}

// addedUp is what was added to single periods of each budget, in all of them together.
func (h *stepHome) addedUp() map[string]int64 {
	h.t.Helper()
	out := map[string]int64{}
	for _, b := range h.budgets() {
		for _, minor := range b.PeriodBoosts {
			out[b.ID] += minor
		}
	}
	return out
}
