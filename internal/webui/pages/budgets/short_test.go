// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package budgets_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// The plan has money left and the accounts do not. The page said that $428 was left to spend and lasts, while Home
// said how much the household was short.
func TestThePlanMayNotSayThatAllIsWellWhenTheAccountsAreShort(t *testing.T) {
	app, api := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Members, domain.Member{ID: "ana", Name: "Ana"}, domain.Member{ID: "ben", Name: "Ben"})
	account := func(id string, balance int64) {
		kerneltest.Seed(t, app.Fixture, kernel.Accounts, domain.Account{ID: id, Name: id, Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "USD", OwnerID: domain.GroupOwnerID, OpeningBalance: usd(balance)})
	}
	account("spare", 1_000_000_00)
	s := open(t, app, api, "/budgets")
	s.WaitFor("an answer about the plan alone", has(s, "You have $428 left to spend until Mar 31."))
	if strings.Contains(s.Text(), "short until") {
		t.Errorf("nothing is short: %s", s.Text())
	}

	account("joint", -1_100_000_00)
	s = open(t, app, api, "/budgets")
	s.WaitFor("both in one sentence", has(s, "The plan has $428 left, but your accounts are $", "short until Mar 31.", "See what has to be paid"))
	for _, praise := range []string{"left to spend", "At this pace", "a day", "Decide what gets it"} {
		if strings.Contains(s.Text(), praise) {
			t.Errorf("the page still says %q: %s", praise, s.Text())
		}
	}
	s = open(t, app, api, "/budgets?member=ana")
	s.WaitFor("the same for one person", has(s, "The plan has $428 left, but Ana’s accounts are $", "See what the household has to pay"))

	spend(t, app.Fixture, "feast", "food", "", 50000)
	s = open(t, app, api, "/budgets")
	s.WaitFor("two things to say", has(s, "All in all you are $72 over your budgets for March 2026. Your accounts are $"))
	s = open(t, app, api, "/budgets?month=2026-02")
	s.WaitFor("a month that is over", has(s, "February"))
	if strings.Contains(s.Text(), "short until") {
		t.Errorf("February knows nothing of today: %s", s.Text())
	}
	app.Identity.Become(domain.RoleViewer)
	s = open(t, app, api, "/budgets")
	s.WaitFor("somebody who only looks", has(s, "Your accounts are $", "See what has to be paid"))
}

// With the bills covered, the page still said that $428 was left to spend while Home said that all of it is needed.
func TestThePlanMayNotPromiseWhatGoalsNeed(t *testing.T) {
	app, api := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Members, domain.Member{ID: "ana", Name: "Ana"}, domain.Member{ID: "ben", Name: "Ben"})
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, domain.Account{ID: "spare", Name: "Spare", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "USD", OwnerID: domain.GroupOwnerID, OpeningBalance: usd(1_000_000_00)})
	kerneltest.Seed(t, app.Fixture, kernel.Goals, domain.Goal{ID: "house", Name: "House", OwnerID: domain.GroupOwnerID, TargetAmount: usd(9_000_000_00), CurrentAmount: usd(0), TargetDate: app.Today().AddDate(0, 1, 0)})
	s := open(t, app, api, "/budgets")
	s.WaitFor("what is missing for goals", has(s, "The plan has $428 left, but $", "is missing until Mar 31 for goals and planned transfers."))
	for _, praise := range []string{"left to spend", "At this pace", "Decide what gets it"} {
		if strings.Contains(s.Text(), praise) {
			t.Errorf("the page still says %q: %s", praise, s.Text())
		}
	}
	if href, _ := s.Find("link", "See how it adds up on Home").Attr("href"); href != "/" {
		t.Errorf("the way to the sum leads to %q", href)
	}
	s = open(t, app, api, "/budgets?member=ana")
	s.WaitFor("the same for one person", has(s, "The plan has $428 left, but after Ana’s bills $"))

	spend(t, app.Fixture, "feast", "food", "", 50000)
	s = open(t, app, api, "/budgets")
	s.WaitFor("a plan that promises nothing", has(s, "All in all you are $72 over your budgets for March 2026."))
	if strings.Contains(s.Text(), "is missing until") {
		t.Errorf("says more than it has to: %s", s.Text())
	}
}
