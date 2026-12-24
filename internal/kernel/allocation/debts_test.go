// SPDX-License-Identifier: MIT

package allocation

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// carLoan is a goal to pay off a loan. With a link it names the account, and without one only its name does.
func carLoan(debtID string, linked bool, target money.Money) domain.Goal {
	goal := wish("payoff", target)
	goal.Name, goal.CreatedAt = "Pay off the "+debtID, on(3, 1)
	if linked {
		goal.AccountID = debtID
	}
	return goal
}

// A goal that pays off a debt is no second place for the same money (#734).
func TestAGoalForADebtIsNoPlaceOfItsOwn(t *testing.T) {
	goal := carLoan("loan", true, usd(2622000))
	goal.TargetDate = on(6, 30)
	h := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(5000000)), owes("loan", usd(-2622000), 6)}, goal, wish("trip", usd(5000)))
	h.rule(t, func(*Rules) {})
	p := h.plan(t, Ask{Amount: some(4000000)})
	if ids := order(p); slices.Contains(ids, "goal:payoff") || !slices.Contains(ids, "goal:trip") {
		t.Errorf("places are %v", ids)
	}
	loan := find(t, p, "account:loan")
	same(t, "the goals of the loan", loan.Goals, []Choice{{ID: "payoff", Name: "Pay off the loan"}})
	if *loan.Lacks != usd(2622000) || loan.Gets.Amount > 2622000 || !loan.Day.Equal(on(6, 30)) || loan.Monthly == nil || *loan.Monthly != usd(655500) {
		t.Errorf("the loan is %+v", loan)
	}
	if slices.ContainsFunc(p.LeftOut, func(l LeftOut) bool { return l.RecordID == "payoff" }) {
		t.Errorf("the goal is with the loan and left out as well: %+v", p.LeftOut)
	}
}

// An unrated goal linked to a debt must still appear in LeftOut and Missing (#740).
func TestAnUnratedGoalForADebtIsLeftOutWithItsCurrency(t *testing.T) {
	goal := carLoan("loan", true, money.New(300000, "JPY"))
	goal.CurrentAmount = money.New(50000, "JPY")
	h := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(500000)), owes("loan", usd(-200000), 6)}, goal)
	h.rule(t, func(*Rules) {})
	p := h.plan(t, Ask{Amount: some(100000)})
	if !slices.ContainsFunc(p.LeftOut, func(l LeftOut) bool {
		return l.RecordID == "payoff" && l.Why == NoRate && l.Currency == "JPY"
	}) {
		t.Errorf("unrated debt goal disappeared from LeftOut: %+v", p.LeftOut)
	}
	if !slices.Contains(p.Opening.Missing, "JPY") {
		t.Errorf("Opening.Missing = %v, want JPY", p.Opening.Missing)
	}
}

// A loan without interest is no place, unless a goal is there to pay it off.
func TestAGoalMakesAnInterestFreeDebtAPlace(t *testing.T) {
	accounts := []domain.Account{holds("checking", domain.TypeChecking, usd(500000)), owes("loan", usd(-80000), 0)}
	for linked, places := range map[bool][]string{false: nil, true: {"account:loan"}} {
		h := household(t, accounts, carLoan("loan", linked, usd(80000)))
		h.rule(t, func(*Rules) {})
		same(t, fmt.Sprint("linked ", linked), slices.Sorted(slices.Values(order(h.plan(t, Ask{})))), places)
	}
}

// Nobody has said whether the two are one. The debt can have the money, and the goal says why it gets
// none, until somebody answers.
func TestAGoalThatLooksLikeADebtWaitsForTheAnswer(t *testing.T) {
	h := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(5000000)), owes("loan", usd(-2622000), 6)}, carLoan("loan", false, usd(2622000)))
	h.rule(t, func(*Rules) {})
	p := h.plan(t, Ask{Amount: some(4000000)})
	same(t, "left out", p.LeftOut, []LeftOut{{ID: "goal:payoff", RecordID: "payoff", Name: "Pay off the loan", Kind: Goal, Why: MaybeDebt, DebtID: "loan", Debt: "The loan"}})
	if loan := find(t, p, "account:loan"); loan.Goals != nil || !loan.Gets.IsPositive() {
		t.Errorf("the loan is %+v", loan)
	}

	no := carLoan("loan", false, usd(2622000))
	no.NotDebts = []string{"loan"}
	h = household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(5000000)), owes("loan", usd(-2622000), 6)}, no)
	h.rule(t, func(*Rules) {})
	if p := h.plan(t, Ask{}); len(p.LeftOut) > 0 || !slices.Contains(order(p), "goal:payoff") {
		t.Errorf("they are two things, and it is left out: %+v", p.LeftOut)
	}
}

// Whatever a household owes and saves for, a debt and the goals for it never get more than the debt
// together.
func TestADebtAndItsGoalsNeverGetMoreThanTheDebt(t *testing.T) {
	random := rand.New(rand.NewPCG(26220, 734))
	full, waits := 0, 0
	for range 250 {
		accounts := []domain.Account{holds("checking", domain.TypeChecking, usd(random.Int64N(4_000_000)))}
		var goals []domain.Goal
		owed := map[string]int64{}
		for i := range 1 + int(random.Int64N(3)) {
			id := []string{"loan", "visa", "mortgage"}[i]
			owed[id] = 1 + random.Int64N(1_500_000)
			accounts = append(accounts, owes(id, usd(-owed[id]), float64(random.Int64N(30))))
			if random.Int64N(4) > 0 {
				goal := carLoan(id, random.Int64N(2) == 0, usd(1+random.Int64N(2_000_000)))
				goal.ID = "for-" + id
				if random.Int64N(2) == 0 {
					goal.TargetDate = on(time.Month(4+int(random.Int64N(8))), 1)
				}
				goals = append(goals, goal)
			}
		}
		goals = append(goals, wish("trip", usd(1+random.Int64N(500_000))))
		h := household(t, accounts, goals...)
		mix := []string{MixPlan, MixBalanced}[int(random.Int64N(2))]
		h.rule(t, func(r *Rules) { r.MixID, r.Split = mix, []Split{Each, Order}[int(random.Int64N(2))] })
		p := h.plan(t, Ask{Amount: some(1 + random.Int64N(6_000_000))})
		gets := parts(p)
		for id, owes := range owed {
			together := gets["account:"+id] + gets["goal:for-"+id]
			if together > owes {
				t.Fatalf("%d of %d owed on the %s go to it and its goal: %v", together, owes, id, gets)
			}
			if together == owes {
				full++
			}
		}
		if slices.ContainsFunc(p.LeftOut, func(l LeftOut) bool { return l.Why == MaybeDebt }) {
			waits++
		}
	}
	if full < 20 || waits < 20 {
		t.Errorf("%d debts were paid in full, %d households were asked: too few to say anything", full, waits)
	}
}
