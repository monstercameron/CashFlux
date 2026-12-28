// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"reflect"
	"regexp"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

func (u *undoing) stored(id string) domain.Budget {
	u.t.Helper()
	b, err := kernel.Query(u.ctx, u.h.Kernel, func(r kernel.Reader) (domain.Budget, error) { return kernel.Require(r, kernel.Budgets, id) })
	u.ok(err)
	return b
}

func (u *undoing) weekStart(day settings.WeekStart) kernel.Receipt {
	u.t.Helper()
	return u.done(u.h.Settings.SetWeekStart(u.ctx, day))
}

// The weeks begin on Monday and again on Sunday, with other days between, or a payday comes and goes: then every period has
// the days and the amounts that it had, also what was added to this week and to later ones.
func TestWeeksThereAndBack(t *testing.T) {
	for _, period := range []budgets.Period{budgets.Weekly, budgets.EveryTwoWeeks} {
		for _, today := range []int{1, 4, 8, 15, 22, 30} {
			w := monthlyFood(t, period, true, utcDay(2026, 4, today))
			w.raise(w.today(), 12_34)
			w.raise(w.today().AddDate(0, 0, 31), 56_78)
			before, was := w.finished(), w.paper.lines(utcDay(2026, 7, 1))
			for _, first := range []time.Weekday{time.Monday, time.Saturday, time.Monday, time.Sunday} {
				w.setWeeks(plainWeeks{first: first})
				w.check(w.h, true)
				w.sameMonths(before)
			}
			if period == budgets.EveryTwoWeeks {
				w.setWeeks(plainWeeks{payday: w.today().AddDate(0, 0, -5)})
				w.setWeeks(plainWeeks{payday: w.today().AddDate(0, 0, -9)})
				w.setWeeks(plainWeeks{})
			}
			for _, line := range was {
				day, err := time.Parse(time.DateOnly, line.From)
				must(t, err)
				if is := w.line(w.h, day); is != line {
					t.Fatalf("%s\nis %+v and was %+v", w.did, is, line)
				}
			}
		}
	}
}

// A budget that was added after other weeks, or removed before them, is no obstacle to Undo, on the Activity page as well.
// What comes back counts by the weeks of the household from this period on, and its earlier ones are as they were.
func TestUndoAroundOtherWeeks(t *testing.T) {
	u := newUndoing(t)
	u.weekly("week", "Weekly food")
	u.now = u.now.AddDate(0, 0, 14) // April 29, a Wednesday
	was, before := u.stored("week"), u.lineOf("week", aprilDay(8))
	gone := u.removeBudget("week")
	weeks := u.weekStart(settings.WeekMonday)
	if problem := u.undo(gone.EntryID); problem != "" {
		t.Fatalf("the removal cannot be undone: %s", problem)
	}
	if is := u.lineOf("week", aprilDay(8)); !reflect.DeepEqual(is, before) {
		t.Errorf("a finished week was\n%+v\nand is\n%+v", before, is)
	}
	if is := u.lineOf("week", aprilDay(29)); is.From != "2026-04-27" {
		t.Errorf("this week begins on %s, want Monday the 27th", is.From)
	}
	added, err := u.h.Budgets.Add(u.ctx, budgets.Draft{ID: "new", Name: "New", OwnerID: budgets.Shared, CategoryIDs: []string{"c-food"}, Period: budgets.EveryTwoWeeks, Amount: dollars(90_00), Day: aprilDay(29)})
	u.done(added.Receipt, err)
	if problem := u.undo(weeks.EntryID); problem != "" {
		t.Fatalf("the change of the weeks cannot be undone: %s", problem)
	}
	if is := u.lineOf("week", aprilDay(29)); is.From != "2026-04-26" || is.To != "2026-05-02" {
		t.Errorf("this week is %+v, want Sunday the 26th to Saturday", is)
	}
	if is := u.stored("week"); !reflect.DeepEqual(is.LimitHistory, was.LimitHistory) || !reflect.DeepEqual(u.lineOf("week", aprilDay(8)), before) {
		t.Errorf("the budget was\n%+v\nand is\n%+v", was, is)
	}
	if day, err := time.Parse(time.DateOnly, u.lineOf("new", aprilDay(29)).From); err != nil || day.Weekday() != time.Sunday {
		t.Errorf("the budget that was added since begins on %s (%v), want a Sunday", day, err)
	}
}

func (u *undoing) lineOf(id string, day time.Time) plainLine {
	u.t.Helper()
	why, err := u.h.Budgets.Why(u.ctx, id, day)
	u.ok(err)
	l := why.Line
	return plainLine{From: l.From.Format(time.DateOnly), To: l.To.Format(time.DateOnly), Base: l.Base.Amount, Raised: l.Raised.Amount, CarriedIn: l.CarriedIn.Amount, Limit: l.Limit.Amount, Spent: l.Spent.Amount, Left: l.Left.Amount}
}

// A backup from before budgets said by which weeks they count shows what it showed, and gets other weeks as any
// household does: from this period on.
func TestAnOlderBackupKeepsItsWeeks(t *testing.T) {
	for _, period := range []budgets.Period{budgets.Weekly, budgets.EveryTwoWeeks} {
		w := monthlyFood(t, period, true, utcDay(2026, 4, 22))
		w.raise(w.today(), 12_34)
		before := w.finished()
		raw, err := w.app.ExportJSON()
		must(t, err)
		old := regexp.MustCompile(`"gridHistory":\s*\{[^{}]*(\{[^{}]*\}[^{}]*)*\},?`).ReplaceAll(raw, nil)
		if len(old) == len(raw) {
			t.Fatal("the backup has no weeks to leave out")
		}
		w.setWeeks(plainWeeks{first: time.Monday}) // Reading the backup takes this back.
		w.weeks, w.paper.stretches, w.paper.earlier = plainWeeks{}, w.paper.earlier[0].stretches, nil
		w.paper.moveRaises(*w.paper, w.today(), w.today())
		must(t, w.app.ImportJSON(old))
		w.paper.raised = map[time.Time]int64{}
		start, _ := w.paper.around(w.today())
		w.paper.raised[start] = 12_34
		if b := w.app.Budgets()[0]; len(b.GridHistory) > 0 {
			t.Fatalf("read from an older backup it has %v", b.GridHistory)
		}
		w.sameMonths(before)
		w.check(w.h, true)
		for _, first := range []time.Weekday{time.Monday, time.Saturday} {
			w.setWeeks(plainWeeks{first: first})
			w.sameMonths(before)
			w.check(w.h, true)
		}
	}
}

// What a budget has left of a finished month to set aside for a goal is the same with other weeks, also when it counts by
// weeks since this month.
func TestLeftoverOfAFinishedMonthWithOtherWeeks(t *testing.T) {
	for _, period := range []budgets.Period{budgets.Weekly, budgets.EveryTwoWeeks, budgets.Monthly} {
		for _, today := range []int{2, 6, 20} {
			w := monthlyFood(t, budgets.Monthly, false, utcDay(2026, 4, today))
			w.raise(utcDay(2026, 3, 15), 700_00)
			food := w.app.Budgets()[0]
			food.PeriodTopups = nil // The money came from another budget: what comes from nowhere goes to no goal.
			must(t, w.app.PutBudget(food))
			if period != budgets.Monthly {
				w.setRhythm(period, 150_00)
			}
			must(t, w.app.PutAccount(domain.Account{ID: "save", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: dollars(9000_00)}))
			must(t, w.app.PutGoal(domain.Goal{ID: "roof", Name: "Roof", TargetAmount: dollars(90_000_00), OwnerID: budgets.Shared, Scope: domain.ScopeShared, AccountID: "save"}))
			answered(w.h.Budgets.SetLeftoverRule(w.ctx, budgets.LeftoverRule{On: true, GoalID: "roof", BudgetIDs: []string{"food"}}))(t)
			before := answered(w.h.Budgets.Leftover(w.ctx, ""))(t)
			if !before.Found.IsPositive() {
				t.Fatalf("%s: nothing is left: %+v", period, before)
			}
			for _, next := range []plainWeeks{{first: time.Monday}, {first: time.Saturday}, {first: time.Saturday, payday: w.today().AddDate(0, 0, -3)}} {
				w.setWeeks(next)
				if is := answered(w.h.Budgets.Leftover(w.ctx, ""))(t); fmt.Sprint(is) != fmt.Sprint(before) {
					t.Errorf("%s\nleft over was %+v\nand is %+v", w.did, before, is)
				}
			}
		}
	}
}
