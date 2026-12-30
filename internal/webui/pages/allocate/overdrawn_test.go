// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package allocate_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// An overdrawn account came first with the reason "Money here earns 0.1% a year. $700 earns about $1 a year.",
// which hid why it is first and was not true. After sharing out it got the same $700 again.
func TestAnOverdrawnAccountSaysWhyItIsFirst(t *testing.T) {
	app, api := household(t, true)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, domain.Account{ID: "low", Name: "Bills account", Type: domain.TypeChecking, Class: domain.ClassAsset,
		Currency: "USD", OpeningBalance: usd(-700_00), APY: 0.1, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, BalanceAsOf: kerneltest.Now})
	s := open(t, app, api, "/allocate")
	for _, says := range []string{"Bills account comes first", "It is overdrawn by $700.", "$876.47 covers it.", "Covers the overdraft"} {
		s.WaitFor(says, has(s, says))
	}
	s.WaitFor("no interest", hasNot(s, "Money here earns 0.1% a year."))

	s = open(t, app, api, "/allocate?open=account:low")
	s.WaitFor("why it is there", has(s, "Fix my finances brings accounts back to zero before it pays off other debts."))

	s = open(t, app, api, "/allocate")
	s.WaitFor("the button", has(s, "Share out $1,300"))
	s.Press("button", "Share out $1,300")
	s.WaitFor("the message", has(s, "Shared out $1,300"))
	s = open(t, app, api, "/allocate?amount=100")
	s.WaitFor("the card", has(s, "Blue Card"))
	s.WaitFor("nothing for the overdraft", hasNot(s, "Covers the overdraft"))
}

// A goal whose day has passed said that it needs money "by Mar 1", which nobody can do any more.
func TestAGoalWhoseDayHasPassed(t *testing.T) {
	app, api := household(t, true)
	kerneltest.Seed(t, app.Fixture, kernel.Goals, domain.Goal{ID: "late", Name: "Bike", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, TargetAmount: usd(600_00), CurrentAmount: usd(0),
		TargetDate: kerneltest.Now.AddDate(0, 0, -17)})
	s := open(t, app, api, "/allocate?open=goal:late")
	s.WaitFor("why it is there", has(s, "It was meant for Mar 1 and needs $600 more."))
	s.WaitFor("the same in the list", has(s, "Needs $600 more, was meant for Mar 1"))
}
