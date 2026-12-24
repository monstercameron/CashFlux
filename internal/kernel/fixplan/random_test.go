// SPDX-License-Identifier: MIT

package fixplan_test

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/fixplan"
	"github.com/monstercameron/CashFlux/internal/money"
)

// One step is the current one, or the plan is complete. A step that lacks something says so and is not
// judged. The same records entered in another order give the same page.
func TestAnyHouseholdHasOneStep(t *testing.T) {
	complete, lacking := 0, map[fixplan.LackKind]int{}
	for round := range uint64(600) {
		dice := rand.New(rand.NewPCG(400, round))
		plan := []fixplan.PlanKind{fixplan.OrderOfOperations, fixplan.BabySteps}[dice.IntN(2)]
		accounts := []domain.Account{holds("checking", domain.TypeChecking, usd([]int64{0, 50_000, 900_000}[dice.IntN(3)]))}
		if dice.IntN(4) == 0 {
			accounts = append(accounts, holds("yen", domain.TypeSavings, money.New(5000, "JPY")))
		}
		noRate := map[string]bool{}
		for i := range dice.IntN(4) {
			kind := []domain.AccountType{domain.TypeCreditCard, domain.TypeLoan, domain.TypeMortgage}[dice.IntN(3)]
			debt := owes(fmt.Sprint("debt", i), kind, usd(-10_000*dice.Int64N(3)), []float64{-1, 3, 25, 25}[dice.IntN(4)])
			noRate[debt.ID] = debt.InterestRateAPR == nil
			accounts = append(accounts, debt)
		}
		transactions := months()[:2*dice.IntN(4)]
		answers := map[fixplan.StepKind]fixplan.Answer{}
		eager := dice.IntN(2) == 0
		for _, step := range []fixplan.StepKind{fixplan.Deductibles, fixplan.Match, fixplan.RothAndHealth, fixplan.Limits, fixplan.Quarter, fixplan.Fifteen, fixplan.Ahead, fixplan.College} {
			if eager {
				answers[step] = fixplan.Yes
			} else if dice.IntN(2) == 0 {
				answers[step] = []fixplan.Answer{fixplan.Yes, fixplan.No, fixplan.NotMine}[dice.IntN(3)]
			}
		}
		var first fixplan.Page
		for turn := range 2 {
			h := household(t, "USD", accounts, transactions...)
			h.choose(t, plan)
			for step, answer := range answers {
				h.say(t, step, answer)
			}
			page := h.page(t)
			if turn == 0 {
				first = page
			} else if !reflect.DeepEqual(page, first) {
				t.Errorf("round %d: entered in another order the page is\n%+v, not\n%+v", round, page, first)
			}
			slices.Reverse(accounts)
			slices.Reverse(transactions)
		}

		now := slices.IndexFunc(first.Steps, func(s fixplan.Step) bool { return s.State != fixplan.Done })
		if now < 0 {
			complete++
			now = len(first.Steps)
		}
		if first.Now != now {
			t.Errorf("round %d: step %d is the current one, want %d", round, first.Now, now)
		}
		for _, step := range first.Steps {
			if (step.State == fixplan.Unknown) != (step.Lack != nil) {
				t.Errorf("round %d: %s is %s and lacks %+v", round, step.Kind, step.State, step.Lack)
			}
			if step.Lack != nil {
				lacking[step.Lack.Kind]++
			}
			switch step.Kind {
			case fixplan.Reserve:
				if len(transactions) == 0 && step.State != fixplan.Unknown {
					t.Errorf("round %d: without a month of records the reserve is %s", round, step.State)
				}
			case fixplan.ExpensiveDebt:
				open := slices.ContainsFunc(step.Debts, func(d fixplan.Debt) bool { return noRate[d.AccountID] })
				known := slices.ContainsFunc(step.Debts, func(d fixplan.Debt) bool { return !noRate[d.AccountID] })
				if open && !known && step.State != fixplan.Unknown {
					t.Errorf("round %d: with a debt of unknown interest the step is %s", round, step.State)
				}
			}
			if answer, asked := answers[step.Kind]; asked && answer != step.Answer && step.Kind != fixplan.Deductibles {
				t.Errorf("round %d: %s has the answer %s, want %s", round, step.Kind, step.Answer, answer)
			} else if !asked && len(step.Answers) > 0 && step.State != fixplan.Ask {
				t.Errorf("round %d: %s is %s, and nobody has answered", round, step.Kind, step.State)
			}
		}
	}
	for _, kind := range []fixplan.LackKind{fixplan.InterestRate, fixplan.ExchangeRate, fixplan.Month} {
		if lacking[kind] < 5 {
			t.Errorf("%s was missing only %d times", kind, lacking[kind])
		}
	}
	if complete < 3 {
		t.Errorf("only %d plans were complete", complete)
	}
}
