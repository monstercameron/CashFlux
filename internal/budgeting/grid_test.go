// SPDX-License-Identifier: MIT

package budgeting

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// The week that runs goes from Monday the 12th on. Sunday the 11th is a day of its own, with its part of the amount.
func TestChangeGrid(t *testing.T) {
	sunday, monday := Grid{WeekStart: time.Sunday}, Grid{WeekStart: time.Monday}
	today := in2026(10, 14)
	budget := domain.Budget{
		ID: "b", Period: domain.PeriodWeekly, Limit: usd(30000),
		PeriodBoosts:   map[string]int64{"2026-10-04": 100, "2026-10-11": 5000, "2026-10-18": -300},
		PeriodTopups:   map[string]int64{"2026-10-11": 700},
		LimitHistory:   map[string]int64{"2026-10-04": 30000, "2026-10-25": 40000},
		PeriodNotes:    map[string]string{"2026-10-11": "Guests"},
		RolloverStart:  in2026(10, 4),
		EffectiveFrom:  in2026(10, 4),
		RecurringCover: &domain.RecurringCover{LastAppliedPeriod: "2026-10-11"},
	}
	there, err := ChangeGrid(budget, sunday, monday, today)
	if err != nil {
		t.Fatal(err)
	}
	want := budget
	want.GridHistory = map[string]Grid{"2026-10-11": sunday, "2026-10-12": monday}
	want.PeriodBoosts = map[string]int64{"2026-10-04": 100, "2026-10-12": 5000, "2026-10-19": -300}
	want.PeriodTopups = map[string]int64{"2026-10-12": 700}
	want.LimitHistory = map[string]int64{"2026-10-04": 30000, "2026-10-26": 40000}
	want.PeriodNotes = map[string]string{"2026-10-12": "Guests"}
	want.RecurringCover = &domain.RecurringCover{LastAppliedPeriod: "2026-10-12"}
	if !reflect.DeepEqual(there, want) {
		t.Errorf("got  %+v\nwant %+v", there, want)
	}
	for day, amount := range map[int]int64{4: 30000, 11: 4286, 12: 30000} {
		start, end := RangeOn(there, in2026(10, day), time.Monday, time.Time{})
		if window, err := ActivePeriod(there, start, end); err != nil || start.Day() != day || window.Base != usd(amount) {
			t.Errorf("October %d: from %s to %s with %v, %v", day, start.Format(time.DateOnly), end.Format(time.DateOnly), window.Base, err)
		}
	}
	back, err := ChangeGrid(there, monday, sunday, today)
	if err != nil {
		t.Fatal(err)
	}
	if back.GridHistory = nil; !reflect.DeepEqual(back, budget) {
		t.Errorf("back: %+v", back)
	}
}

// What names no period of its week goes with the week, and is added to what is there. A day that nobody can read stops
// the change.
func TestChangeGridWithDamagedRecords(t *testing.T) {
	sunday, monday, today := Grid{WeekStart: time.Sunday}, Grid{WeekStart: time.Monday}, in2026(10, 14)
	budget := domain.Budget{
		ID: "b", Period: domain.PeriodWeekly, PeriodBoosts: map[string]int64{"2026-10-11": 5000, "2026-10-12": 1},
		PeriodNotes: map[string]string{"2026-10-11": "Guests", "2026-10-12": "Cake"},
	}
	met, err := ChangeGrid(budget, sunday, monday, today)
	if err != nil || met.PeriodBoosts["2026-10-12"] != 5001 || met.PeriodNotes["2026-10-12"] != "Guests\nCake" {
		t.Errorf("got %+v, %v", met, err)
	}
	for name, spoil := range map[string]func(*domain.Budget){
		"boost": func(b *domain.Budget) { b.PeriodBoosts = map[string]int64{"soon": 1} },
		"topup": func(b *domain.Budget) { b.PeriodTopups = map[string]int64{"soon": 1} },
		"limit": func(b *domain.Budget) { b.LimitHistory = map[string]int64{"soon": 1} },
		"note":  func(b *domain.Budget) { b.PeriodNotes = map[string]string{"soon": "x"} },
		"cover": func(b *domain.Budget) { b.RecurringCover = &domain.RecurringCover{LastAppliedPeriod: "soon"} },
		"rhythm": func(b *domain.Budget) {
			b.PeriodHistory = map[string]domain.Period{"2026-01-01": domain.PeriodMonthly, "soon": domain.PeriodWeekly}
		},
	} {
		broken := domain.Budget{Period: domain.PeriodWeekly}
		spoil(&broken)
		if _, err := ChangeGrid(broken, sunday, monday, today); err == nil {
			t.Errorf("%s: a date that is none was dropped", name)
		}
	}
}

// Several changes in one week count as one, and the last one alone says what the week is.
func TestSeveralGridsInOnePeriod(t *testing.T) {
	today := in2026(10, 14)
	budget := StartBudget(domain.Budget{ID: "b", Period: domain.PeriodWeekly, Limit: usd(30000)}, in2026(9, 1), time.Sunday, time.Time{})
	budget.EffectiveFrom = budget.RolloverStart
	budget = budget.WithPeriodBoost(in2026(10, 11), 5000)
	grids := []Grid{{WeekStart: time.Sunday}, {WeekStart: time.Monday}, {WeekStart: time.Saturday}, {WeekStart: time.Wednesday}}
	through := func(b domain.Budget, order ...int) domain.Budget {
		household := grids[0]
		for _, i := range order {
			var err error
			if b, err = ChangeGrid(b, household, grids[i], today); err != nil {
				t.Fatal(err)
			}
			household = grids[i]
		}
		return b
	}
	for _, order := range [][]int{{1, 2}, {2, 1, 3, 2}, {3, 1, 2}, {1, 0, 2}} {
		if one, all := through(budget, 2), through(budget, order...); !reflect.DeepEqual(one, all) {
			t.Errorf("%v: %+v\nat once: %+v", order, all, one)
		}
	}
	if back := through(budget, 1, 2, 3, 0); !reflect.DeepEqual(back, budget) {
		t.Errorf("back again: %+v\nwas %+v", back, budget)
	}
	// In its first week a budget begins on the new day when that is earlier, and on its old one again after going back.
	first := StartBudget(domain.Budget{ID: "b", Period: domain.PeriodWeekly, Limit: usd(30000)}, today, time.Monday, time.Time{})
	first.EffectiveFrom = first.RolloverStart
	earlier, err := ChangeGrid(first, grids[1], grids[0], today)
	if start, end := RangeOn(earlier, today, time.Sunday, time.Time{}); err != nil || earlier.EffectiveFrom.Day() != 11 || start.Day() != 11 || end.Day() != 18 || earlier.LimitHistory["2026-10-11"] != 30000 {
		t.Errorf("the first week: %+v, %v", earlier, err)
	}
	if back, err := ChangeGrid(earlier, grids[0], grids[1], today); err != nil || !reflect.DeepEqual(back, first) {
		t.Errorf("the first week again: %+v, %v\nwas %+v", back, err, first)
	}
	// Another payday changes no week, and the same one two weeks later changes nothing at all.
	if same, err := ChangeGrid(budget, grids[0], Grid{Payday: today}, today); err != nil || len(same.GridHistory) != 1 || same.PeriodBoosts["2026-10-11"] != 5000 {
		t.Errorf("another payday: %+v, %v", same, err)
	}
	monthly := domain.Budget{ID: "m", Period: domain.PeriodMonthly, PeriodBoosts: map[string]int64{"2026-10-01": 1}}
	if same := through(monthly, 1); !reflect.DeepEqual(same, monthly) {
		t.Errorf("a month: %+v", same)
	}
}

// A budget that begins later has the new weeks from its first day, with all that is planned for it.
func TestAnotherGridBeforeABudgetBegins(t *testing.T) {
	for _, c := range []struct {
		period       domain.Period
		grid         Grid
		began, wants string
	}{
		{domain.PeriodWeekly, Grid{WeekStart: time.Monday}, "2026-11-01", "2026-11-02"},
		{domain.PeriodWeekly, Grid{WeekStart: time.Saturday}, "2026-11-01", "2026-11-07"}, // October 31 is in another month.
		{domain.PeriodBiweekly, Grid{Payday: in2026(10, 30)}, "2026-11-01", "2026-11-13"},
	} {
		began := dayOf(c.began)
		b := domain.Budget{ID: "b", Period: c.period, Limit: usd(30000), EffectiveFrom: began, RolloverStart: began, LimitHistory: map[string]int64{c.began: 30000}, PeriodBoosts: map[string]int64{c.began: 5000}}
		moved, err := ChangeGrid(b, Grid{Payday: in2026(11, 1)}, c.grid, in2026(10, 14))
		if err != nil || moved.EffectiveFrom.Format(time.DateOnly) != c.wants || !moved.RolloverStart.Equal(moved.EffectiveFrom) || moved.PeriodBoosts[c.wants] != 5000 || moved.LimitHistory[c.wants] != 30000 {
			t.Errorf("%s, %v: %+v, %v", c.period, c.grid, moved, err)
		}
		if start, _ := RangeOn(moved, moved.EffectiveFrom, c.grid.WeekStart, c.grid.Payday); !start.Equal(moved.EffectiveFrom) {
			t.Errorf("%s, %v: it begins within the period from %s", c.period, c.grid, start.Format(time.DateOnly))
		}
	}
}

// Whatever budgets were and however often the weeks and the payday change: no period that is over changes in any way,
// what was added is never lost, the periods follow each other, and changes of one day count as the last of them.
func TestRandomGrids(t *testing.T) {
	periods := []domain.Period{domain.PeriodWeekly, domain.PeriodBiweekly, domain.PeriodSemimonthly, domain.PeriodMonthly, domain.PeriodQuarterly, domain.PeriodYearly}
	for seed := range uint64(500) {
		r := rand.New(rand.NewPCG(seed, 11))
		household := Grid{WeekStart: time.Weekday(r.IntN(7))}
		day := in2026(1, 1+r.IntN(60))
		b := StartBudget(domain.Budget{ID: "b", Period: periods[r.IntN(6)], Limit: usd(int64(1 + r.IntN(900_00)))}, day, household.WeekStart, household.Payday)
		b.EffectiveFrom = b.RolloverStart
		if r.IntN(4) == 0 {
			b.GridHistory, b.LimitHistory = nil, nil // As an older app saved it.
		}
		story := fmt.Sprintf("seed %d: %s from %s, %v", seed, b.Period, day.Format(time.DateOnly), household)
		for range 12 {
			day = day.AddDate(0, 0, r.IntN(20))
			start, _ := RangeOn(b, day.AddDate(0, 0, r.IntN(40)-10), household.WeekStart, household.Payday)
			if ActiveOn(b, start) {
				b = b.WithPeriodBoost(start, int64(1+r.IntN(50_00)))
			}
			var err error
			view := ViewPeriod{Anchor: day, Now: day}
			if r.IntN(4) == 0 {
				view.Anchor = dateutil.AddMonths(dateutil.MonthStart(day), 1) // The page of the next month.
			}
			view.WeekStart, view.PayCycleAnchor = household.WeekStart, household.Payday
			on := view.Own(b).Anchor
			switch next := periods[r.IntN(6)]; r.IntN(4) {
			case 0:
				b, err = NewAmount(b, int64(1+r.IntN(900_00)), on, day, household.WeekStart, household.Payday)
			case 1:
				if next != RhythmOn(b, on) {
					b, err = ChangePeriod(b, next, int64(1+r.IntN(900_00)), on, day, household.WeekStart, household.Payday)
				}
			default:
				grid := Grid{WeekStart: time.Weekday(r.IntN(7)), Payday: household.Payday}
				if r.IntN(2) == 0 {
					grid = Grid{WeekStart: household.WeekStart, Payday: day.AddDate(0, 0, r.IntN(28)-14)}
				}
				before := b
				if b, err = ChangeGrid(b, household, grid, day); err != nil {
					break
				}
				story += fmt.Sprintf("\n%s: %v", day.Format(time.DateOnly), grid)
				overStays(t, story, before, b, household, grid, day)
				if added(b) != added(before) || needsGrid(b) && OtherGrid(b, grid) {
					t.Fatalf("%s\n%d was added before, and now %d\n%+v\n%+v", story, added(before), added(b), before, b)
				}
				household = grid
			}
			if err != nil {
				t.Fatalf("%s: %v", story, err)
			}
			story += fmt.Sprintf("\n%s: %s, %v", day.Format(time.DateOnly), b.Period, b.Limit)
			inOrder(t, story, b, household.WeekStart, household.Payday)
			if mended := MendFirstDay(b, household); !reflect.DeepEqual(mended, b) {
				t.Fatalf("%s\nmended %+v\nof     %+v", story, mended, b)
			}
		}
	}
}

// overStays checks that no period that ended by a day differs after another grid. One that an earlier change of the
// weeks cut short in this month ends on the day on which it would have ended, see EndedIn: until then the changes count as
// one, unless a new amount holds since the cut.
func overStays(t *testing.T, story string, before, after domain.Budget, was, is Grid, day time.Time) {
	t.Helper()
	running, _ := RangeOn(before, day, was.WeekStart, was.Payday)
	for at := latest(in2025(12), before.EffectiveFrom); at.Before(running); {
		start, end := RangeOn(before, at, was.WeekStart, was.Payday)
		_, amount := before.LimitHistory[end.Format(time.DateOnly)]
		if _, whole := wholeRangeOn(before, start, was); whole.After(day) && slices.ContainsFunc(gridChanges(before), end.Equal) && !end.Before(dateutil.MonthStart(day)) && !amount {
			break
		}
		start2, end2 := RangeOn(after, at, is.WeekStart, is.Payday)
		one, errA := ActivePeriod(before, start, end)
		two, errB := ActivePeriod(after, start2, end2)
		if errA != nil || errB != nil || !start.Equal(start2) || !end.Equal(end2) || one != two || RhythmOn(before, at) != RhythmOn(after, at) || before.PeriodBoost(start) != after.PeriodBoost(start) {
			t.Fatalf("%s\nthe period from %s to %s with %v is now from %s to %s with %v\n%+v\n%+v", story, start.Format(time.DateOnly), end.Format(time.DateOnly), one, start2.Format(time.DateOnly), end2.Format(time.DateOnly), two, before, after)
		}
		at = end
	}
	if before.EffectiveFrom.Equal(running) { // Its first period may begin earlier, or on its old day again.
		if start, _ := RangeOn(after, day, is.WeekStart, is.Payday); start.Before(running) && !start.Equal(after.EffectiveFrom) || !dateutil.MonthStart(after.EffectiveFrom).Equal(dateutil.MonthStart(running)) {
			t.Fatalf("%s\nit began on %v, and now on %v", story, before.EffectiveFrom, after.EffectiveFrom)
		}
		return
	}
	if !before.EffectiveFrom.After(day) && (!before.EffectiveFrom.Equal(after.EffectiveFrom) || !before.RolloverStart.Equal(after.RolloverStart)) {
		t.Fatalf("%s\nit began on %v and carries from %v, and now on %v from %v", story, before.EffectiveFrom, before.RolloverStart, after.EffectiveFrom, after.RolloverStart)
	}
}
