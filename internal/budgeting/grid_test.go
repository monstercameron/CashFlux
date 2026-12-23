// SPDX-License-Identifier: MIT

package budgeting

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func TestChangeGrid(t *testing.T) {
	sunday, monday := Grid{WeekStart: time.Sunday}, Grid{WeekStart: time.Monday}
	budget := domain.Budget{
		ID: "b", Period: domain.PeriodWeekly,
		PeriodBoosts:   map[string]int64{"2026-10-11": 5000, "2026-10-18": -300},
		PeriodTopups:   map[string]int64{"2026-10-11": 700},
		LimitHistory:   map[string]int64{"2026-10-11": 30000},
		PeriodNotes:    map[string]string{"2026-10-11": "Guests"},
		RolloverStart:  time.Date(2026, time.October, 11, 0, 0, 0, 0, time.UTC),
		EffectiveFrom:  time.Date(2026, time.October, 11, 0, 0, 0, 0, time.UTC),
		RecurringCover: &domain.RecurringCover{LastAppliedPeriod: "2026-10-11"},
	}
	there, err := ChangeGrid(budget, sunday, monday)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(there.PeriodBoosts, map[string]int64{"2026-10-12": 5000, "2026-10-19": -300}) || there.RecurringCover.LastAppliedPeriod != "2026-10-12" || there.RolloverStart.Day() != 12 || there.EffectiveFrom.Day() != 12 {
		t.Errorf("got %+v", there)
	}
	back, err := ChangeGrid(there, monday, sunday)
	if err != nil || !reflect.DeepEqual(back, budget) {
		t.Errorf("back: %+v, %v", back, err)
	}

	// Two dates in one week, which only a damaged record has.
	budget.PeriodBoosts = map[string]int64{"2026-10-11": 5000, "2026-10-12": 1}
	budget.LimitHistory = map[string]int64{"2026-10-11": 30000, "2026-10-12": 40000}
	budget.PeriodNotes = map[string]string{"2026-10-11": "Guests", "2026-10-12": "Cake"}
	met, err := ChangeGrid(budget, sunday, monday)
	if err != nil || met.PeriodBoosts["2026-10-12"] != 5001 || met.LimitHistory["2026-10-12"] != 40000 || met.PeriodNotes["2026-10-12"] != "Guests\nCake" {
		t.Errorf("got %+v, %v", met, err)
	}
	for name, spoil := range map[string]func(*domain.Budget){
		"boost": func(b *domain.Budget) { b.PeriodBoosts = map[string]int64{"soon": 1} },
		"topup": func(b *domain.Budget) { b.PeriodTopups = map[string]int64{"soon": 1} },
		"limit": func(b *domain.Budget) { b.LimitHistory = map[string]int64{"soon": 1} },
		"note":  func(b *domain.Budget) { b.PeriodNotes = map[string]string{"soon": "x"} },
		"cover": func(b *domain.Budget) { b.RecurringCover = &domain.RecurringCover{LastAppliedPeriod: "soon"} },
	} {
		broken := domain.Budget{Period: domain.PeriodWeekly}
		spoil(&broken)
		if _, err := ChangeGrid(broken, sunday, monday); err == nil {
			t.Errorf("%s: a date that is none was dropped", name)
		}
	}
}

// A budget began on Monday the 12th. With weeks from Sunday its first week begins on the 11th, before the
// budget did, and had a limit of zero.
func TestTheFirstWeekKeepsItsLimitInAnotherGrid(t *testing.T) {
	monday := time.Date(2026, time.October, 12, 0, 0, 0, 0, time.UTC)
	budget := domain.Budget{ID: "b", Period: domain.PeriodWeekly, Limit: usd(30000), LimitHistory: map[string]int64{"2026-10-12": 30000}, RolloverStart: monday, EffectiveFrom: monday}
	moved, err := ChangeGrid(budget, Grid{WeekStart: time.Monday}, Grid{WeekStart: time.Sunday})
	if err != nil {
		t.Fatal(err)
	}
	if first, err := BudgetBaseAt(moved, monday.AddDate(0, 0, -1)); err != nil || first != usd(30000) {
		t.Errorf("the first week has %v, %v", first, err)
	}
}

// The first day of a budget becomes the first day of a period of the new kind. Months in which it had a
// limit keep one, and the present one always has it.
func TestChangePeriodMovesTheFirstDay(t *testing.T) {
	day := func(month time.Month, day int) time.Time { return time.Date(2026, month, day, 0, 0, 0, 0, time.UTC) }
	for _, c := range []struct {
		from, to          domain.Period
		began, now, wants time.Time
	}{
		{domain.PeriodWeekly, domain.PeriodMonthly, day(3, 15), day(3, 18), day(3, 1)},
		{domain.PeriodWeekly, domain.PeriodMonthly, day(3, 29), day(3, 30), day(3, 1)},
		{domain.PeriodWeekly, domain.PeriodMonthly, day(3, 29), day(4, 2), day(4, 1)}, // The week belongs to April by now.
		{domain.PeriodQuarterly, domain.PeriodMonthly, day(1, 1), day(3, 18), day(1, 1)},
		{domain.PeriodMonthly, domain.PeriodWeekly, day(4, 1), day(5, 20), day(4, 5)},
		{domain.PeriodMonthly, domain.PeriodYearly, day(3, 1), day(5, 20), day(1, 1)},
		{domain.PeriodMonthly, domain.PeriodWeekly, day(5, 1), day(3, 18), day(4, 26)}, // It begins later.
		{domain.PeriodMonthly, domain.PeriodYearly, time.Time{}, day(5, 20), time.Time{}},
	} {
		budget := domain.Budget{ID: "b", Period: c.from, Limit: usd(100), EffectiveFrom: c.began}
		got, err := ChangePeriod(budget, c.to, 200, c.now, time.Sunday, time.Time{})
		if err != nil || !got.EffectiveFrom.Equal(c.wants) {
			t.Errorf("%s from %s to %s on %s: begins on %s, want %s, %v", c.from, c.began.Format(time.DateOnly), c.to, c.now.Format(time.DateOnly), got.EffectiveFrom.Format(time.DateOnly), c.wants.Format(time.DateOnly), err)
		}
		budget.Period = c.to
		stored := domain.Budget{ID: "b", Period: c.from, Limit: usd(100), EffectiveFrom: c.began}
		if whole, err := PrepareBudgetWrite(budget, &stored, c.now, time.Sunday, time.Time{}); err != nil || !whole.EffectiveFrom.Equal(c.wants) {
			t.Errorf("%s to %s, stored as a whole: begins on %s, %v", c.from, c.to, whole.EffectiveFrom.Format(time.DateOnly), err)
		}
	}
}
