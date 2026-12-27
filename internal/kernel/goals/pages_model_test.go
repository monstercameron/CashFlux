// SPDX-License-Identifier: MIT

package goals

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// numbers reads "1:2:3" as numbers.
func numbers(t *testing.T, cell string) []int64 {
	t.Helper()
	var out []int64
	for _, part := range strings.Split(cell, ":") {
		n, err := strconv.ParseInt(part, 10, 64)
		if err != nil {
			t.Fatalf("%q: %v", cell, err)
		}
		out = append(out, n)
	}
	return out
}

func listed(cell string) []string {
	if cell == "-" {
		return nil
	}
	return strings.Split(cell, ";")
}

// monthDay is a day of a month counted from June 2026.
func monthDay(month, day int64) time.Time { return on(2026, time.June+time.Month(month), int(day)) }

func dayOf(t *testing.T, cell string) time.Time {
	t.Helper()
	if cell == "-" {
		return time.Time{}
	}
	at := numbers(t, cell)
	return monthDay(at[0], at[1])
}

// modelGoal is the goal of a line of goal-pages.tsv. It saves in no account.
func modelGoal(t *testing.T, cells []string, code string) domain.Goal {
	t.Helper()
	amount := func(n int64) money.Money { return money.New(n, code) }
	goal := domain.Goal{ID: "goal", Name: "Goal", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		CurrentAmount: amount(numbers(t, cells[0])[0]), TargetAmount: amount(numbers(t, cells[1])[0]),
		TargetDate: dayOf(t, cells[3]), CreatedAt: dayOf(t, cells[4])}
	if set := numbers(t, cells[2])[0]; set > 0 {
		goal.MonthlyContribution = amount(set)
	}
	for i, cell := range listed(cells[5]) {
		m := numbers(t, cell)
		day, id := monthDay(m[0], m[1]), fmt.Sprint("move", i)
		switch kind := m[3]; kind {
		case 0, 1:
			goal.Contributions = append(goal.Contributions, domain.GoalContribution{ID: id, Amount: amount(m[2]), At: day.Add(20 * time.Hour), Opening: kind == 1})
		case 5:
			goal.ContributionHistory = append(goal.ContributionHistory, domain.GoalMonthTotal{Month: day.Format("2006-01"), Amount: amount(m[2]), Count: 2})
		default:
			kinds := map[int64]domain.GoalMoveKind{2: domain.GoalMoveOut, 3: domain.GoalMoveSpent, 4: domain.GoalMoveBack}
			goal.Moves = append(goal.Moves, domain.GoalMove{ID: id, Kind: kinds[kind], Day: day, Amount: amount(m[2])})
		}
	}
	for _, cell := range listed(cells[6]) {
		p := numbers(t, cell)
		goal.Pauses = append(goal.Pauses, domain.GoalPause{From: monthDay(p[0], p[1]), Until: monthDay(p[2], p[3])})
	}
	return goal
}

// TestGoalPagesMatchTheProvedModel compares the Goals page and the drawer of a goal with
// formal/lean/CashFlux/GoalPages.lean.
func TestGoalPagesMatchTheProvedModel(t *testing.T) {
	lines, answered := leanvectors.Lines(t, "goal-pages.tsv"), map[Case]int{}
	for i, line := range lines {
		cells := strings.Split(line, "\t")
		if len(cells) != 21 {
			t.Fatalf("line %d has %d columns", i+1, len(cells))
		}
		t.Run(fmt.Sprintf("line %d", i+1), func(t *testing.T) {
			answered[checkGoalLine(t, cells)]++
		})
	}
	if len(lines) < 120 || answered[Done] < 5 || answered[Lacking] < 5 || answered[Open] < 5 || answered[Partly] < 5 {
		t.Errorf("%d lines say too little: %v", len(lines), answered)
	}
}

func checkGoalLine(t *testing.T, cells []string) Case {
	code := []string{"USD", "JPY", "KWD"}[numbers(t, cells[0])[0]]
	f := kerneltest.New(t)
	f.Clock.Set(time.Date(2026, time.June, 15, 22, 30, 0, 0, time.FixedZone("UTC-5", -5*60*60)))
	_, err := do(t, f, func(tx *kernel.Tx) error { return kernel.PutSettings(tx, settings.Settings{BaseCurrency: code}) })
	ok(t, err)
	wanted := cells[9:]
	number := func(i int) int64 { return numbers(t, wanted[i])[0] }
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Currency: code, OpeningBalance: money.New(numbers(t, cells[8])[0], code)})
	kerneltest.Seed(t, f, kernel.Goals, modelGoal(t, cells[1:8], code))
	area := service{f.Kernel}

	got, err := area.Goal(t.Context(), "goal")
	ok(t, err)
	amountOr := func(m *money.Money) int64 {
		if m == nil {
			return -1
		}
		return m.Amount
	}
	same(t, "the month's part", amountOr(got.Monthly), number(0))
	in, err := ask(t.Context(), area, func(in look) (look, error) { return in, nil })
	ok(t, err)
	g, _ := in.Goal("goal")
	same(t, "what this month still needs", g.Needs.Amount, number(1))
	same(t, "the part after this month", amountOr(got.Later), number(2))
	same(t, "set aside this month", g.Aside.Amount, number(3))
	if number(4) != 0 && number(2) >= 0 {
		same(t, "used this month", amountOr(got.Used), number(4))
	}
	same(t, "percent", int64(got.Percent), number(5))
	if got.Standing == OnTrack || got.Standing == Behind {
		same(t, "expected", int64(got.Expected), number(6))
	}
	same(t, "months with the part", []int64{int64(got.MonthsMet), int64(got.Months)}, []int64{number(7), number(8)})
	var past []string
	for _, p := range got.Past {
		month := int64(p.Day.Year()-2026)*12 + int64(p.Day.Month()-time.June)
		if month < 0 {
			same(t, "the day of a month", p.Day, monthEnd(p.Day))
			past = append(past, fmt.Sprintf("%d:%d", month, p.Amount.Amount))
		}
	}
	same(t, "the past", past, listed(wanted[9]))
	if last := got.Past[len(got.Past)-1]; last.Day != f.Today() || last.Amount != g.Have {
		t.Errorf("the past ends with %+v", last)
	}

	page, err := area.Page(t.Context(), View{})
	ok(t, err)
	if !g.Active() || got.Monthly == nil {
		return page.Opening.Case
	}
	if page.Opening.Case != Done {
		same(t, "what is free", page.Opening.Free.Amount, numbers(t, cells[8])[0])
	}
	same(t, "the answer", page.Opening.Case, []Case{Done, Lacking, Open, Partly}[number(10)])
	same(t, "its amount", page.Opening.Amount.Amount.Amount, number(11))
	return page.Opening.Case
}
