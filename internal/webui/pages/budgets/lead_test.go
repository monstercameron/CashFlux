// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package budgets_test

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func spend(t *testing.T, f *kerneltest.Fixture, id, category, member string, amount int64) {
	t.Helper()
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: id, Date: date(3, 6), CategoryID: category, AccountID: "checking", MemberID: member, Amount: usd(-amount)})
}

func TestTheLeadIsAboutAllBudgets(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/budgets")
	// Rent is paid, and $172 of the $600 for food is gone. Today and 13 days are left.
	s.WaitFor("what is left", has(s, "You have $428 left to spend until Mar 31. That is $30.57 a day.", "At this pace it lasts, with about $", "All budgets", "$1,372.00 of $1,800.00"))
	spend(t, app.Fixture, "feast", "food", "", 50000)
	s = open(t, app, api, "/budgets")
	s.WaitFor("what is over", has(s, "All in all you are $72 over your budgets for March 2026.", "Food is $72 over"))
	if strings.Contains(s.Text(), "At this pace") {
		t.Error("it is over already, so there is no pace to speak of")
	}
}

func TestWhyMoneyIsCountedNowhere(t *testing.T) {
	app, api := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Members, domain.Member{ID: "ana", Name: "Ana"}, domain.Member{ID: "ben", Name: "Ben"})
	kerneltest.Seed(t, app.Fixture, kernel.Budgets,
		domain.Budget{ID: "cuts", Name: "Ana’s hair", CategoryID: "hair", OwnerID: "ana", Scope: domain.ScopeIndividual, Period: domain.PeriodMonthly, Limit: usd(6000)})
	spend(t, app.Fixture, "ben-cut", "hair", "ben", 3000)
	s := open(t, app, api, "/budgets")
	s.WaitFor("the reason", has(s, "Ana’s hair counts only what Ana spends"))
	s.WaitFor("whose budget it is", has(s, "$0.00 of $60.00", "Only what Ana spends"))
	s.Press("button", "Count everyone's spending: Haircuts")
	s.WaitFor("the message", has(s, "Ana’s hair counts what everyone spends"))
	s.WaitFor("all of it", func() bool { return line(t, api, budgets.View{}, "cuts").Spent == usd(7500) })
	s.Press("button", "Undo")
	s.WaitFor("only hers again", func() bool { return line(t, api, budgets.View{}, "cuts").Spent.IsZero() })
}

func TestWhyALimitIsNotTheSetAmount(t *testing.T) {
	app, api := household(t)
	food := line(t, api, budgets.View{}, "food")
	if _, err := api.Raise(t.Context(), budgets.Raise{ID: "food", Stamp: food.Stamp, Day: date(3, 1), Amount: usd(5000)}); err != nil {
		t.Fatal(err)
	}
	s := open(t, app, api, "/budgets")
	s.WaitFor("the reason", has(s, "$172.00 of $650.00", "$600.00, plus $50.00 added"))
}

func TestForgetWhatWasCarriedIn(t *testing.T) {
	app, api := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Budgets,
		domain.Budget{ID: "car", Name: "Car", CategoryID: "car", OwnerID: budgets.Shared, Period: domain.PeriodMonthly, Limit: usd(4000), Rollover: true, RolloverStart: date(1, 1)})
	s := open(t, app, api, "/budgets?open=car")
	s.WaitFor("what it carries", has(s, "Overspent in February", "Since Jan 1"))
	inDrawer(s, "More")
	s.Press("menuitem", "Forget what was carried in")
	s.WaitFor("the message", has(s, "It carries over from this period on."))
	s.WaitFor("a fresh start", has(s, "Since Mar 1"))
}

func TestALimitNamesTheMonthItCarriesFrom(t *testing.T) {
	app, api := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "car-dec-25", Date: date(time.December, 10).AddDate(-1, 0, 0), CategoryID: "car", AccountID: "checking", Amount: usd(-5000)})
	kerneltest.Seed(t, app.Fixture, kernel.Budgets,
		domain.Budget{ID: "car", Name: "Car", CategoryID: "car", OwnerID: budgets.Shared, Period: domain.PeriodMonthly, Limit: usd(4000), Rollover: true})
	s := open(t, app, api, "/budgets?month=2026-01")
	s.WaitFor("the reason", has(s, "$40.00, less", "over in December 2025"))
	s = open(t, app, api, "/budgets?month=2026-04")
	s.WaitFor("same year omits year", has(s, "over in March"))
	if strings.Contains(s.Text(), "over in March 2026") {
		t.Errorf("same year should omit year in carry note: %s", s.Text())
	}
}

func TestDeleteWithHistoryUsesShortLabelWithoutAmount(t *testing.T) {
	app, api := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Budgets,
		domain.Budget{ID: "fun", Name: "Fun", CategoryID: "fun", OwnerID: budgets.Shared, Period: domain.PeriodMonthly, Limit: usd(30000), Rollover: true, RolloverStart: date(time.February, 1), EffectiveFrom: date(time.February, 1)})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "feb-fun", Date: date(time.February, 5), CategoryID: "fun", AccountID: "checking", Amount: usd(-10000)})
	s := open(t, app, api, "/budgets?open=fun")
	s.WaitFor("carried in", has(s, "Left from February", "$200.00"))
	inDrawer(s, "More")
	s.WaitFor("history entry", has(s, "Delete from past months too"))
	if strings.Contains(s.Text(), "the $200 it carried over goes with it") {
		t.Errorf("history menu entry should not include carried amount: %s", s.Text())
	}
}
