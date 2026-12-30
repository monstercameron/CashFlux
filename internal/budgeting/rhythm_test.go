// SPDX-License-Identifier: MIT

package budgeting

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func in2026(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }

func groceries(period domain.Period, amount int64, began time.Time) domain.Budget {
	b := StartBudget(domain.Budget{ID: "b", Period: period, Limit: money.New(amount, "USD")}, began, time.Monday, time.Time{})
	b.EffectiveFrom = b.RolloverStart
	return b
}

func changed(t *testing.T, b domain.Budget, period domain.Period, amount int64, day time.Time) domain.Budget {
	t.Helper()
	b, err := ChangePeriod(b, period, amount, day, day, time.Monday, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// March 2026 begins on a Sunday, so the week with March 18 is that of the 16th.
func TestAnotherRhythmKeepsThePeriodsBefore(t *testing.T) {
	type period struct{ day, start, end, base string }
	for _, tt := range []struct {
		name string
		b    domain.Budget
		want []period
	}{
		{"from a month to a week", changed(t, groceries(domain.PeriodMonthly, 310_00, in2026(1, 1)), domain.PeriodWeekly, 70_00, in2026(3, 18)), []period{
			{"2026-02-10", "2026-02-01", "2026-03-01", "310.00"}, {"2026-03-15", "2026-03-01", "2026-03-16", "150.00"}, {"2026-03-18", "2026-03-16", "2026-03-23", "70.00"},
		}},
		{"from a week to a month", changed(t, groceries(domain.PeriodWeekly, 70_00, in2026(1, 5)), domain.PeriodMonthly, 310_00, in2026(3, 18)), []period{
			{"2026-02-25", "2026-02-23", "2026-03-01", "60.00"}, {"2026-03-01", "2026-03-01", "2026-04-01", "310.00"}, {"2026-02-20", "2026-02-16", "2026-02-23", "70.00"},
		}},
		{"to a week that began in the month before", changed(t, groceries(domain.PeriodMonthly, 300_00, in2026(1, 1)), domain.PeriodWeekly, 70_00, in2026(4, 1)), []period{
			{"2026-03-31", "2026-03-01", "2026-04-01", "300.00"}, {"2026-04-01", "2026-04-01", "2026-04-06", "50.00"}, {"2026-04-06", "2026-04-06", "2026-04-13", "70.00"},
		}},
		{"to a quarter of which two months are over", changed(t, groceries(domain.PeriodMonthly, 300_00, in2026(1, 1)), domain.PeriodQuarterly, 900_00, in2026(3, 18)), []period{
			{"2026-02-10", "2026-02-01", "2026-03-01", "300.00"}, {"2026-03-18", "2026-03-01", "2026-04-01", "310.00"}, {"2026-04-01", "2026-04-01", "2026-07-01", "900.00"},
		}},
		{"from a year", changed(t, groceries(domain.PeriodYearly, 3650_00, in2026(1, 1)), domain.PeriodMonthly, 200_00, in2026(3, 18)), []period{
			{"2026-02-10", "2026-01-01", "2026-03-01", "590.00"}, {"2026-03-18", "2026-03-01", "2026-04-01", "200.00"},
		}},
		{"there and back in one month", changed(t, changed(t, groceries(domain.PeriodMonthly, 310_00, in2026(1, 1)), domain.PeriodWeekly, 70_00, in2026(3, 18)), domain.PeriodMonthly, 310_00, in2026(3, 20)), []period{
			{"2026-02-10", "2026-02-01", "2026-03-01", "310.00"}, {"2026-03-18", "2026-03-01", "2026-04-01", "310.00"},
		}},
		{"with nothing before", changed(t, groceries(domain.PeriodMonthly, 310_00, in2026(3, 1)), domain.PeriodWeekly, 70_00, in2026(3, 18)), []period{
			{"2026-03-01", "2026-03-01", "2026-03-02", "10.00"}, {"2026-03-18", "2026-03-16", "2026-03-23", "70.00"},
		}},
	} {
		for _, p := range tt.want {
			day, _ := time.Parse(time.DateOnly, p.day)
			start, end := RangeOn(tt.b, day, time.Monday, time.Time{})
			window, err := ActivePeriod(tt.b, start, end)
			got := period{p.day, start.Format(time.DateOnly), end.Format(time.DateOnly), fmt.Sprintf("%d.%02d", window.Base.Amount/100, window.Base.Amount%100)}
			if err != nil || got != p {
				t.Errorf("%s: %v (%v), want %v", tt.name, got, err, p)
			}
		}
	}
	if b := changed(t, changed(t, groceries(domain.PeriodMonthly, 310_00, in2026(1, 1)), domain.PeriodWeekly, 70_00, in2026(3, 18)), domain.PeriodMonthly, 310_00, in2026(3, 20)); b.PeriodHistory != nil {
		t.Errorf("a budget that is monthly all along remembers %v", b.PeriodHistory)
	}
}

// What was added for one period stays with it, and that of the running one goes on with the new one.
func TestAnotherRhythmKeepsWhatWasAdded(t *testing.T) {
	b := groceries(domain.PeriodMonthly, 310_00, in2026(1, 1))
	b.PeriodBoosts = map[string]int64{"2026-02-01": 5_00, "2026-03-01": 20_00, "2026-04-01": 7_00}
	b.PeriodNotes = map[string]string{"2026-02-01": "Snow", "2026-03-01": "Guests"}
	b.RecurringCover = &domain.RecurringCover{LastAppliedPeriod: "2026-03-01"}
	b = changed(t, b, domain.PeriodWeekly, 70_00, in2026(3, 18))
	if want := map[string]int64{"2026-02-01": 5_00, "2026-03-16": 20_00, "2026-04-13": 7_00}; !maps.Equal(b.PeriodBoosts, want) {
		t.Errorf("added: %v, want %v", b.PeriodBoosts, want)
	}
	if want := map[string]string{"2026-02-01": "Snow", "2026-03-16": "Guests"}; !maps.Equal(b.PeriodNotes, want) || b.RecurringCover.LastAppliedPeriod != "2026-03-16" {
		t.Errorf("notes: %v, cover of %s", b.PeriodNotes, b.RecurringCover.LastAppliedPeriod)
	}
	b = changed(t, b, domain.PeriodMonthly, 310_00, in2026(3, 27))
	if want := map[string]int64{"2026-02-01": 5_00, "2026-03-01": 20_00, "2026-04-01": 7_00}; !maps.Equal(b.PeriodBoosts, want) {
		t.Errorf("and back: %v, want %v", b.PeriodBoosts, want)
	}
}

// Another rhythm and back on one day leaves a budget as it was, also after several changes: nothing was cut. One that
// was there before the month is so later in the month too. With another amount the budget is as if only that had been
// changed.
func TestThereAndBackCutsNothing(t *testing.T) {
	periods := []domain.Period{domain.PeriodWeekly, domain.PeriodBiweekly, domain.PeriodSemimonthly, domain.PeriodMonthly, domain.PeriodQuarterly, domain.PeriodYearly}
	for _, began := range []time.Time{in2026(1, 1), in2026(3, 25), in2026(4, 8)} {
		for _, was := range periods {
			for _, to := range periods {
				for _, days := range []int{0, 5, 20} {
					if days > 0 && began.Month() == time.April {
						continue // What was added this month gets the rhythm of a later day as any other does.
					}
					b := groceries(was, 70_00, began)
					b.PeriodBoosts = map[string]int64{KeyOn(b, in2026(4, 8), time.Monday, time.Time{}): 5_00}
					if was == to || days > 0 && RhythmStart(was, in2026(4, 8+days), time.Monday, time.Time{}) != RhythmStart(was, in2026(4, 8), time.Monday, time.Time{}) {
						b.PeriodBoosts = nil // It belongs to the period that runs, which is another one then.
					}
					there := changed(t, b, to, 300_00, in2026(4, 8))
					for name, middle := range map[string]domain.Budget{"at once": there, "over a second one": changed(t, there, periods[(slices.Index(periods, to)+1)%6], 90_00, in2026(4, 8+days/2))} {
						if back := changed(t, middle, was, 70_00, in2026(4, 8+days)); was != to && middle.Period != was && !reflect.DeepEqual(back, b) {
							t.Errorf("%s from %s, %s, and back after %d days %s:\n%+v\n%+v", was, began.Format(time.DateOnly), to, days, name, back, b)
						}
					}
				}
			}
		}
	}
	week := groceries(domain.PeriodWeekly, 70_00, in2026(1, 1))
	want, err := NewAmount(week, 80_00, in2026(4, 8), in2026(4, 8), time.Monday, time.Time{})
	if back := changed(t, changed(t, week, domain.PeriodMonthly, 300_00, in2026(4, 8)), domain.PeriodWeekly, 80_00, in2026(4, 8)); err != nil || !reflect.DeepEqual(back, want) {
		t.Errorf("with another amount:\n%+v\n%+v, %v", back, want, err)
	}
	// The week with the first of April began in March and keeps its amount. On the page of a coming April the next
	// one gets the new amount, and in a running April this one gets the difference for itself.
	first := in2026(4, 1)
	for name, now := range map[string]time.Time{"coming": in2026(3, 10), "running": first} {
		want, err := NewAmount(week, 80_00, first, now, time.Monday, time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		from := map[string]domain.Budget{"coming": week, "running": want}[name]
		there, err := ChangePeriod(from, domain.PeriodMonthly, 300_00, first, now, time.Monday, time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		if back, err := ChangePeriod(there, domain.PeriodWeekly, 80_00, first, now, time.Monday, time.Time{}); err != nil || !reflect.DeepEqual(back, want) {
			t.Errorf("%s April:\n%+v\n%+v, %v", name, back, want, err)
		}
	}
}

// Another amount for a day before a rhythm that was planned for later replaces that too, like a later amount.
func TestAnAmountReplacesALaterRhythm(t *testing.T) {
	b := changed(t, groceries(domain.PeriodMonthly, 310_00, in2026(1, 1)), domain.PeriodWeekly, 70_00, in2026(4, 1))
	b, err := LimitFrom(b, 400_00, in2026(3, 18), time.Monday, time.Time{})
	if err != nil || b.Period != domain.PeriodMonthly || b.PeriodHistory != nil || b.Limit.Amount != 400_00 {
		t.Fatalf("%v, %v", b, err)
	}
	if base, _ := BudgetBaseAt(b, in2026(2, 1)); base.Amount != 310_00 {
		t.Errorf("February has %v", base)
	}
}

// What was added to a week of that later rhythm goes to the month with it, as with every other change of a rhythm.
func TestAnAmountKeepsWhatWasAddedToALaterWeek(t *testing.T) {
	b := changed(t, groceries(domain.PeriodMonthly, 310_00, in2026(1, 1)), domain.PeriodWeekly, 70_00, in2026(4, 1))
	b = b.WithPeriodBoost(in2026(3, 1), 5_00).WithPeriodBoost(in2026(4, 13), 20_00)
	b, err := LimitFrom(b, 400_00, in2026(3, 18), time.Monday, time.Time{})
	if want := map[string]int64{"2026-03-01": 5_00, "2026-04-01": 20_00}; err != nil || !maps.Equal(b.PeriodBoosts, want) {
		t.Errorf("added %v, want %v, %v", b.PeriodBoosts, want, err)
	}
}

// Whatever the rhythms, the week, the payday and the days on which they change: nothing before the month of a
// change is different afterwards, the periods follow each other without a gap, each day has the rhythm that was
// chosen last, and what was added is never lost. The same holds when the household gets another week or payday.
func TestRandomRhythms(t *testing.T) {
	periods := []domain.Period{domain.PeriodWeekly, domain.PeriodBiweekly, domain.PeriodSemimonthly, domain.PeriodMonthly, domain.PeriodQuarterly, domain.PeriodYearly}
	rates := currency.Rates{Base: "USD"}
	for seed := range uint64(300) {
		r := rand.New(rand.NewPCG(seed, 7))
		weekStart, payday := time.Weekday(r.IntN(7)), time.Time{}
		if r.IntN(2) == 0 {
			payday = in2026(1, 1+r.IntN(14))
		}
		day := in2026(1, 1+r.IntN(90))
		b := StartBudget(domain.Budget{ID: "b", Period: periods[r.IntN(6)], Limit: money.New(int64(1+r.IntN(900_00)), "USD")}, day, weekStart, payday)
		if r.IntN(4) > 0 {
			b.EffectiveFrom = b.RolloverStart
		}
		story := fmt.Sprintf("seed %d, week from %s, payday %s: %s from %s", seed, weekStart, payday.Format(time.DateOnly), b.Period, day.Format(time.DateOnly))
		for range 6 {
			day = day.AddDate(0, 0, r.IntN(50))
			start, _ := RangeOn(b, day.AddDate(0, 0, -r.IntN(60)), weekStart, payday)
			if ActiveOn(b, start) {
				b = b.WithPeriodBoost(start, int64(1+r.IntN(50_00)))
			}
			before, month := b, dateutil.MonthStart(day)
			var err error
			switch r.IntN(4) {
			case 0:
				if from := AmountStart(b, day, weekStart, payday); from.Before(month) {
					month = from // A quarter or a year that runs has one amount.
				}
				b, err = NewAmount(b, int64(1+r.IntN(900_00)), day, day, weekStart, payday)
				story += fmt.Sprintf("\n%s: %v", day.Format(time.DateOnly), b.Limit)
			default:
				next := periods[r.IntN(6)]
				if next == RhythmOn(b, day) {
					continue
				}
				b, err = ChangePeriod(b, next, int64(1+r.IntN(900_00)), day, day, weekStart, payday)
				story += fmt.Sprintf("\n%s: %s, %v", day.Format(time.DateOnly), next, b.Limit)
				if RhythmOn(b, day) != next || b.Period != next {
					t.Fatalf("%s\nit has %s", story, RhythmOn(b, day))
				}
			}
			if err != nil {
				t.Fatalf("%s: %v", story, err)
			}
			sameBefore(t, story, before, b, month, weekStart, payday, rates)
			inOrder(t, story, b, weekStart, payday)
			if was, is := added(before), added(b); was != is && RhythmOn(before, day) != RhythmOn(b, day) {
				t.Fatalf("%s\n%d was added before, and now it is %d: %v, %v", story, was, is, before.PeriodBoosts, b.PeriodBoosts)
			}
		}
		grid := Grid{WeekStart: time.Weekday(r.IntN(7)), Payday: payday}
		moved, err := ChangeGrid(b, Grid{WeekStart: weekStart, Payday: payday}, grid, day)
		if err != nil {
			t.Fatalf("%s: %v", story, err)
		}
		story += fmt.Sprintf("\nthe week from %s", grid.WeekStart)
		inOrder(t, story, moved, grid.WeekStart, grid.Payday)
		if added(moved) != added(b) || !reflect.DeepEqual(MendFirstDay(moved, grid), moved) {
			t.Fatalf("%s\nadded %d, and now %d; mended %+v\nof %+v", story, added(b), added(moved), MendFirstDay(moved, grid), moved)
		}
	}
}

func added(b domain.Budget) (sum int64) {
	for _, amount := range b.PeriodBoosts {
		sum += amount
	}
	return sum
}

// sameBefore checks that the months before one have the plan and the periods they had. A budget that began in this month
// has none before it: a year for all of its days begins in January, and another rhythm takes those months away again.
func sameBefore(t *testing.T, story string, before, after domain.Budget, month time.Time, weekStart time.Weekday, payday time.Time, rates currency.Rates) {
	t.Helper()
	first := in2025(10)
	if began := dateutil.MonthStart(firstBegan(before, weekStart, payday)); !before.EffectiveFrom.IsZero() && began.After(first) {
		first = began
	}
	for from := first; from.Before(month); from = dateutil.AddMonths(from, 1) {
		until := dateutil.AddMonths(from, 1)
		if !ActiveOn(before, until.AddDate(0, 0, -1)) {
			continue
		}
		was, errA := PlanOf(before, from, until, rates)
		is, errB := PlanOf(after, from, until, rates)
		if errA != nil || errB != nil || was != is {
			t.Fatalf("%s\n%s allowed %v (%v), and now %v (%v)\n%+v\n%+v", story, from.Format("January 2006"), was, errA, is, errB, before, after)
		}
	}
	for day := first; day.Before(month); day = day.AddDate(0, 0, 1) {
		if !ActiveOn(before, day) {
			continue
		}
		start, end := RangeOn(before, day, weekStart, payday)
		start2, end2 := RangeOn(after, day, weekStart, payday)
		if !start.Equal(start2) || !end2.Equal(end) && end2.Before(month) {
			t.Fatalf("%s\n%s was in the period from %s to %s, and is in that from %s to %s", story, day.Format(time.DateOnly), start.Format(time.DateOnly), end.Format(time.DateOnly), start2.Format(time.DateOnly), end2.Format(time.DateOnly))
		}
		if !end.After(month) && before.PeriodBoost(start) != after.PeriodBoost(start) {
			t.Fatalf("%s\n%d was added from %s on, and now %d", story, before.PeriodBoost(start), start.Format(time.DateOnly), after.PeriodBoost(start))
		}
	}
}

func in2025(m time.Month) time.Time { return time.Date(2025, m, 1, 0, 0, 0, 0, time.UTC) }

// inOrder checks that the periods of a budget follow each other, hold what is recorded for them, and that the parts
// of a period that was cut add up to no more than it had.
func inOrder(t *testing.T, story string, b domain.Budget, weekStart time.Weekday, payday time.Time) {
	t.Helper()
	keys := map[string]bool{}
	start, end := RangeOn(b, latest(in2025(9), b.EffectiveFrom), weekStart, payday)
	for start.Before(in2026(24, 1)) {
		if !end.After(start) {
			t.Fatalf("%s\nthe period from %s ends on %s", story, start.Format(time.DateOnly), end.Format(time.DateOnly))
		}
		keys[start.Format(time.DateOnly)] = true
		for _, day := range []time.Time{start, start.AddDate(0, 0, dateutil.DaysBetween(start, end)/2), end.Add(-time.Nanosecond)} {
			if from, to := RangeOn(b, day, weekStart, payday); !from.Equal(start) || !to.Equal(end) {
				t.Fatalf("%s\n%s is in the period from %s to %s and in that from %s to %s", story, day.Format(time.DateTime), start.Format(time.DateOnly), end.Format(time.DateOnly), from.Format(time.DateOnly), to.Format(time.DateOnly))
			}
		}
		window, err := ActivePeriod(b, start, end)
		whole, errW := BaseInPeriod(b, start, end)
		if err != nil || errW != nil || window.Base.Amount > whole.Amount {
			t.Fatalf("%s\nfrom %s it has %v of %v (%v, %v)", story, start.Format(time.DateOnly), window.Base, whole, err, errW)
		}
		start, end = RangeOn(b, end, weekStart, payday)
	}
	for key := range b.PeriodBoosts {
		if !keys[key] {
			t.Fatalf("%s\n%s was added on %s, which begins no period: %v", story, money.New(b.PeriodBoosts[key], "USD"), key, b.PeriodHistory)
		}
	}
	for _, first := range []time.Time{b.RolloverStart, b.EffectiveFrom} {
		if key := first.Format(time.DateOnly); !first.IsZero() && !keys[key] {
			t.Fatalf("%s\nit begins on %s, which begins no period: %v", story, key, b.PeriodHistory)
		}
	}
}

// A week that a new rhythm ends on March 1 would have ended on March 2, so it is one of March: February was finished
// without it.
func TestAPeriodCutShortEndsInItsOwnMonth(t *testing.T) {
	weeks := groceries(domain.PeriodWeekly, 70_00, in2026(1, 5))
	year := changed(t, weeks, domain.PeriodYearly, 3650_00, in2026(3, 18))
	ended := func(b domain.Budget, month time.Month) (out []string) {
		for _, p := range EndedIn(b, in2026(month, 1), in2026(month+1, 1), time.Monday, time.Time{}) {
			out = append(out, p.Start.Format(time.DateOnly))
		}
		return out
	}
	for _, tt := range []struct {
		name  string
		b     domain.Budget
		month time.Month
		want  []string
	}{
		{"weeks", weeks, 2, []string{"2026-01-26", "2026-02-02", "2026-02-09", "2026-02-16"}},
		{"February before a year", year, 2, []string{"2026-01-26", "2026-02-02", "2026-02-09", "2026-02-16"}},
		{"March with the end of the weeks", year, 3, []string{"2026-02-23"}},
		{"April within the year", year, 4, nil},
		{"December of the year", year, 12, []string{"2026-03-01"}},
		{"a month until the weeks begin", changed(t, groceries(domain.PeriodMonthly, 310_00, in2026(1, 1)), domain.PeriodWeekly, 70_00, in2026(3, 18)), 3,
			[]string{"2026-03-01", "2026-03-16", "2026-03-23"}},
	} {
		if got := ended(tt.b, tt.month); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: ended %v, want %v", tt.name, got, tt.want)
		}
	}
}

// Whatever changes when, each period ends in one month and none is left out.
func TestEachPeriodEndsInOneMonth(t *testing.T) {
	rhythms := []domain.Period{domain.PeriodWeekly, domain.PeriodBiweekly, domain.PeriodSemimonthly, domain.PeriodMonthly, domain.PeriodQuarterly, domain.PeriodYearly}
	for seed := range uint64(300) {
		random := rand.New(rand.NewPCG(seed, 7))
		b := groceries(rhythms[random.IntN(6)], 70_00, in2026(1, 1))
		for day := in2026(1, 1+random.IntN(60)); day.Before(in2026(12, 1)); day = day.AddDate(0, 0, 1+random.IntN(90)) {
			b = changed(t, b, rhythms[random.IntN(6)], 70_00, day)
		}
		count, last := map[time.Time]int{}, in2026(37, 1)
		for month := in2026(1, 1); month.Before(last); month = month.AddDate(0, 1, 0) {
			for _, p := range EndedIn(b, month, month.AddDate(0, 1, 0), time.Monday, time.Time{}) {
				count[p.Start]++
			}
		}
		for start, end := RangeOn(b, in2026(1, 1), time.Monday, time.Time{}); !end.After(last); start, end = RangeOn(b, end, time.Monday, time.Time{}) {
			if count[start] != 1 {
				t.Fatalf("seed %d: the period from %v with %v ended %d times", seed, start, b.PeriodHistory, count[start])
			}
		}
	}
}

// A week of $70 may have what three whole weeks have carried into it. Another rhythm cuts the running week to two
// days with $20, and the $210 in it still go on: whole weeks count, not the days that are left of one.
func TestAPeriodCutShortLosesNothingCarriedIntoIt(t *testing.T) {
	b := groceries(domain.PeriodWeekly, 70_00, in2026(time.March, 2))
	b.Rollover, b.RolloverCapPeriods, b.RolloverStart = true, 3, in2026(time.March, 2)
	b = changed(t, b, domain.PeriodMonthly, 300_00, in2026(time.April, 1))
	for _, want := range []struct {
		day          time.Time
		carried, has int64
	}{{in2026(time.March, 31), 210_00, 230_00}, {in2026(time.April, 1), 230_00, 530_00}, {in2026(time.May, 1), 530_00, 830_00}, {in2026(time.June, 1), 830_00, 1130_00}, {in2026(time.July, 1), 900_00, 1200_00}} {
		in := ViewInput{Rates: currency.Rates{Base: "USD"}, Base: "USD", Period: ViewPeriod{Anchor: want.day, Now: in2026(time.July, 31), WeekStart: time.Monday}}
		got, err := EvaluateRolloverView(b, in, nil)
		if err != nil || got.Current.CarryIn.Amount != want.carried || got.Current.EffectiveCap.Amount != want.has {
			t.Errorf("%s has %d with %d carried in, %v; want %d and %d", want.day.Format(time.DateOnly), got.Current.EffectiveCap.Amount, got.Current.CarryIn.Amount, err, want.has, want.carried)
		}
	}
}

// Stopping carry-over on a biweekly period that began in the month before must keep the stop boundary
// on the cut period's start when switching to monthly, so the cut days do not start carrying again.
func TestCutPeriodKeepsStoppedCarryBoundary(t *testing.T) {
	anchor := in2026(time.November, 29)
	b := StartBudget(domain.Budget{ID: "b", Period: domain.PeriodBiweekly, Limit: money.New(820_00, "USD")}, in2026(time.September, 1), time.Sunday, anchor)
	b.EffectiveFrom = b.RolloverStart
	b.Rollover, b.RolloverStart = true, in2026(time.September, 1)
	b = StopCarry(b, b, in2026(time.December, 7), time.Sunday, anchor)
	b.Rollover = false
	before := ViewInput{Rates: currency.Rates{Base: "USD"}, Base: "USD", Period: ViewPeriod{Anchor: in2026(time.December, 7), Now: in2026(time.December, 7), WeekStart: time.Sunday, PayCycleAnchor: anchor}}
	if before.CarriesOn(b, anchor) {
		t.Fatalf("expected carry off before rhythm change on 2026-11-29")
	}
	after, err := ChangePeriod(b, domain.PeriodMonthly, 820_00, in2026(time.December, 7), in2026(time.December, 7), time.Sunday, anchor)
	if err != nil {
		t.Fatal(err)
	}
	if before.CarriesOn(after, anchor) {
		t.Errorf("cut period 2026-11-29 started carrying after biweekly -> monthly; CarriedUntil=%v", after.CarriedUntil)
	}
	if !before.CarriesOn(after, in2026(time.November, 15)) {
		t.Errorf("earlier biweekly period 2026-11-15 stopped carrying; CarriedUntil=%v", after.CarriedUntil)
	}
}
