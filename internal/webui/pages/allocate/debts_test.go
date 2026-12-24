// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package allocate_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

const debtQuestion = "Is the goal “Pay off the car loan” there to pay off Car loan?"

// owing adds a car loan of 1,200 dollars and a goal that looks like it.
func owing(t *testing.T, as domain.MemberRole) (*webuitest.App, *webuitest.Screen) {
	t.Helper()
	app, api := household(t, false)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, domain.Account{ID: "car", Name: "Car loan", Type: domain.TypeLoan, Class: domain.ClassLiability,
		Currency: "USD", LiabilitySign: domain.LiabilityNegativeOwed, OpeningBalance: usd(-1_200_00), InterestRateAPR: domain.APR(6),
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, BalanceAsOf: kerneltest.Now})
	kerneltest.Seed(t, app.Fixture, kernel.Goals, domain.Goal{ID: "payoff", Name: "Pay off the car loan", OwnerID: domain.GroupOwnerID,
		Scope: domain.ScopeShared, TargetAmount: usd(1_200_00), CurrentAmount: usd(0), CreatedAt: kerneltest.Now})
	app.Identity.Become(as)
	return app, open(t, app, api, "/allocate")
}

func goalOf(t *testing.T, app *webuitest.App, id string) domain.Goal {
	t.Helper()
	goals, err := kernel.Query(t.Context(), app.Kernel, func(r kernel.Reader) ([]domain.Goal, error) { return kernel.List(r, kernel.Goals) })
	if err != nil {
		t.Fatal(err)
	}
	for _, goal := range goals {
		if goal.ID == id {
			return goal
		}
	}
	t.Fatalf("there is no goal %q", id)
	return domain.Goal{}
}

func TestAGoalForADebt(t *testing.T) {
	app, s := owing(t, domain.RoleOwner)
	s.WaitFor("the question", has(s, debtQuestion))
	s.WaitFor("why the goal gets nothing", has(s, "It may be the same as Car loan"))
	s.Press("button", "Yes")
	s.WaitFor("the message", has(s, "“Pay off the car loan” now pays off Car loan"))
	s.WaitFor("the question to go", hasNot(s, debtQuestion))
	if goal := goalOf(t, app, "payoff"); goal.AccountID != "car" {
		t.Errorf("the goal names the account %q", goal.AccountID)
	}
	s.Press("button", "Undo")
	s.WaitFor("the question again", has(s, debtQuestion))
	if goal := goalOf(t, app, "payoff"); goal.AccountID != "" {
		t.Errorf("after Undo the goal names the account %q", goal.AccountID)
	}
}

func TestAGoalThatIsNoDebt(t *testing.T) {
	app, s := owing(t, domain.RoleOwner)
	s.WaitFor("the question", has(s, debtQuestion))
	s.Press("button", "No")
	s.WaitFor("the message", has(s, "“Pay off the car loan” stays a goal of its own"))
	s.WaitFor("the question to go", hasNot(s, debtQuestion))
	if goal := goalOf(t, app, "payoff"); goal.AccountID != "" {
		t.Errorf("the goal names the account %q", goal.AccountID)
	}
	if strings.Contains(s.Text(), "It may be the same as") {
		t.Error("the goal is still left out")
	}
}

func TestViewersAreNotAsked(t *testing.T) {
	_, s := owing(t, domain.RoleViewer)
	s.WaitFor("why the goal gets nothing", has(s, "It may be the same as Car loan"))
	if has(s, debtQuestion)() {
		t.Error("somebody who may only look is asked")
	}
}

func TestADebtNamesItsGoalAndUnknownCost(t *testing.T) {
	app, api := household(t, false)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, domain.Account{ID: "car", Name: "Car loan", Type: domain.TypeLoan, Class: domain.ClassLiability,
		Currency: "USD", LiabilitySign: domain.LiabilityNegativeOwed, OpeningBalance: usd(-1_200_00),
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, BalanceAsOf: kerneltest.Now})
	kerneltest.Seed(t, app.Fixture, kernel.Goals, domain.Goal{ID: "payoff", Name: "Pay off the car loan", AccountID: "car", OwnerID: domain.GroupOwnerID,
		Scope: domain.ScopeShared, TargetAmount: usd(1_200_00), CurrentAmount: usd(0), CreatedAt: kerneltest.Now})
	s := open(t, app, api, "/allocate?open=account:car")
	s.WaitFor("the unknown cost", has(s, "CashFlux does not know what it costs you."))
	s.WaitFor("the linked goal", has(s, "Your goal “Pay off the car loan” pays it off."))
}
