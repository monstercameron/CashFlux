// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// goalMonths has what Budgets says that goals ask for in this month and the ones after it, and what Planning has taken off
// for them by then.
type goalMonths struct{ budgets, planning []int64 }

// goalHome is a household with $5,000.00 pay a month and one goal.
func goalHome(t *testing.T, today time.Time, draft goals.Draft, debts ...domain.Account) *debtHome {
	t.Helper()
	set := store.Dataset{Accounts: append([]domain.Account{checkingOf()}, debts...), Categories: []domain.Category{{ID: "pay", Name: "Pay", Kind: domain.KindIncome}}}
	for m := time.January; m <= today.Month(); m++ {
		set.Transactions = append(set.Transactions, domain.Transaction{ID: "in" + m.String(), AccountID: "chk", CategoryID: "pay", Date: onDay(2026, m, 1), Amount: dollars(5_000_00), Payee: "Work"})
	}
	h := newDebtHome(t, today, set)
	draft.ID, draft.Name, draft.Measure, draft.Currency, draft.OwnerID = "g", "Goal", goals.Money, "USD", goals.Shared
	_, err := h.h.Goals.Add(t.Context(), draft)
	h.must(err)
	return h
}

// goalMonths reads both pages for this month and more after it.
func (c *debtHome) goalMonths(more int) goalMonths {
	c.t.Helper()
	first := onDay(c.now.Year(), c.now.Month(), 1)
	out := goalMonths{planning: []int64{c.home().Spendable.Goals.Amount.Amount}}
	for i := range more + 1 {
		month := first.AddDate(0, i, 0)
		page, err := c.h.Budgets.Page(c.t.Context(), budgets.View{From: month, To: month.AddDate(0, 1, -1)})
		c.must(err)
		out.budgets = append(out.budgets, page.Goals.Amount.Amount)
		if i == 0 {
			continue
		}
		answer, err := c.h.Planning.Purchase(c.t.Context(), planning.PurchaseTry{Price: "1", Month: month})
		c.must(err)
		until := out.planning[0]
		for _, line := range answer.Lines {
			if line.Kind == planning.LineGoals {
				until -= line.Amount.Amount
			}
		}
		out.planning = append(out.planning, until)
	}
	return out
}

// Whatever a goal asks for in a month ahead, Budgets and Planning say the same about it, and in all months together it is
// what is missing. The bill of a loan pays its part first, in the last month as in every other.
func TestBudgetsAndPlanningSayTheSameAboutTheMonthsOfAGoal(t *testing.T) {
	usd := func(amount int64) *money.Money { m := dollars(amount); return &m }
	for name, c := range map[string]struct {
		home *debtHome
		want []int64 // zero for all months after them
	}{
		// $1,400.00 are owed. The bill of $250.00 is part of the $1,000.00 a month, and pays $250.00 of the last $400.00.
		"the last month of a loan": {goalHome(t, onDay(2026, 4, 1), goals.Draft{Target: usd(1_400_00), Monthly: usd(1_000_00), AccountID: "car"}, carLoan("car", 1_400_00, 250_00, 0, 7)),
			[]int64{750_00, 150_00}},
		"the bill pays the last month": {goalHome(t, onDay(2026, 4, 1), goals.Draft{Target: usd(1_200_00), Monthly: usd(1_000_00), AccountID: "car"}, carLoan("car", 1_200_00, 250_00, 0, 7)),
			[]int64{750_00, 0}},
		// Each month costs 1 % of what is owed. That is $6,000.00 with the $59.41 of April, and after the payments
		// $5,000.00, $4,050.00, $3,090.50, $2,121.41, $1,142.62 and $154.05, which costs $1.54 more in October.
		"a loan with interest": {goalHome(t, onDay(2026, 4, 1), goals.Draft{Target: usd(5_940_59), Monthly: usd(1_000_00), AccountID: "car"}, carLoan("car", 5_940_59, 0, 12, 7)),
			[]int64{1_000_00, 1_000_00, 1_000_00, 1_000_00, 1_000_00, 1_000_00, 155_59}},
		"savings": {goalHome(t, onDay(2026, 4, 9), goals.Draft{Target: usd(1_200_00), Monthly: usd(500_00), AccountID: "chk"}),
			[]int64{500_00, 500_00, 200_00}},
		// The pause ends in this month, and so this month's part is still to come.
		"paused until later this month": {goalHome(t, onDay(2026, 4, 9), goals.Draft{Target: usd(1_200_00), Monthly: usd(500_00), AccountID: "chk"}).pauseGoal(onDay(2026, 4, 25)),
			[]int64{500_00, 500_00, 200_00}},
		"paused until the next month": {goalHome(t, onDay(2026, 4, 9), goals.Draft{Target: usd(1_200_00), Monthly: usd(500_00), AccountID: "chk"}).pauseGoal(onDay(2026, 5, 20)),
			[]int64{0, 500_00, 500_00, 200_00}},
	} {
		t.Run(name, func(t *testing.T) {
			got, sum := c.home.goalMonths(8), int64(0)
			for i, asks := range got.budgets {
				want := int64(0)
				if i < len(c.want) {
					want = c.want[i]
				}
				if sum += want; asks != want || got.planning[i] != sum {
					t.Errorf("month %d: Budgets says %d, want %d; until then Planning has %d, want %d", i, asks, want, got.planning[i], sum)
				}
			}
		})
	}
}

func (c *debtHome) pauseGoal(until time.Time) *debtHome {
	c.t.Helper()
	_, err := c.h.Goals.Pause(c.t.Context(), "g", until)
	c.must(err)
	return c
}

// The bill of this month is paid already. The goal still asks for the rest of its part this month, so the months after it
// ask for that much less.
func TestAGoalAsksForItsRestAlsoAfterTheBillIsPaid(t *testing.T) {
	target, monthly := dollars(1_400_00), dollars(1_000_00)
	h := goalHome(t, onDay(2026, 4, 1), goals.Draft{Target: &target, Monthly: &monthly, AccountID: "car"}, carLoan("car", 1_400_00, 250_00, 0, 7))
	h.on(onDay(2026, 4, 7)).send("chk", "car", dollars(250_00), onDay(2026, 4, 7))
	got := h.goalMonths(3)
	if want := [4]int64{750_00, 150_00}; [4]int64(got.budgets) != want || [4]int64(got.planning) != [4]int64{750_00, 900_00, 900_00, 900_00} {
		t.Errorf("Budgets says %v, want %v; Planning has %v", got.budgets, want, got.planning)
	}
}

// $6,000.00 at 6 % are to be gone by August 31. A pause until March 10 changes nothing about what March brings: it asks for
// $1,017.58 before the pause, in it and after it, with the interest of the first month.
func TestAPauseWithinAMonthChangesNothingAboutALoansGoal(t *testing.T) {
	target := dollars(6_000_00)
	h := goalHome(t, onDay(2026, 3, 1), goals.Draft{Target: &target, Day: onDay(2026, 8, 31), AccountID: "car"}, carLoan("car", 6_000_00, 300_00, 6, 15))
	asks := func(when string) {
		goal, err := h.h.Goals.Goal(t.Context(), "g")
		h.must(err)
		if goal.Monthly == nil || *goal.Monthly != dollars(1_017_58) {
			t.Errorf("%s it asks for %v a month, want $1,017.58", when, goal.Monthly)
		}
		if goals := h.home().Spendable.Goals.Amount; goals != dollars(717_58) {
			t.Errorf("%s Home takes off %v, want $717.58 beside the bill of $300.00", when, goals)
		}
	}
	asks("before the pause")
	h.pauseGoal(onDay(2026, 3, 10))
	asks("in the pause")
	h.on(onDay(2026, 3, 10))
	asks("after the pause")
}
