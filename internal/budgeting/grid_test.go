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
		RecurringCover: &domain.RecurringCover{LastAppliedPeriod: "2026-10-11"},
	}
	there, err := ChangeGrid(budget, sunday, monday)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(there.PeriodBoosts, map[string]int64{"2026-10-12": 5000, "2026-10-19": -300}) || there.RecurringCover.LastAppliedPeriod != "2026-10-12" || there.RolloverStart.Day() != 12 {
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
