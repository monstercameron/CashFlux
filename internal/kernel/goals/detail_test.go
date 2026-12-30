// SPDX-License-Identifier: MIT

package goals

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestAGoalOfAnOlderVersion has months that were added up, one of them unreadable, and no day on
// which it was added.
func TestAGoalOfAnOlderVersion(t *testing.T) {
	goal := wish("trip", on(2026, 6, 30))
	goal.CurrentAmount = usd(23000)
	goal.ContributionHistory = []domain.GoalMonthTotal{{Month: "2025-10", Amount: usd(20000), Count: 2}, {Month: "?", Amount: usd(1)}}
	goal.Contributions = []domain.GoalContribution{{Amount: usd(5000), At: on(2025, 12, 5)}}
	goal.Moves = []domain.GoalMove{
		{ID: "out", Kind: domain.GoalMoveOut, Day: on(2026, 1, 10), Amount: usd(3000)},
		{Kind: domain.GoalMoveBack, Day: on(2026, 2, 3), Amount: usd(1000), TransactionID: "t", Payee: "Garage"}}
	goal.Pauses = []domain.GoalPause{{From: on(2025, 11, 5), Until: on(2025, 11, 20)}}
	_, area := household(t, goal)
	got, err := area.Goal(t.Context(), "trip")
	ok(t, err)
	same(t, "past", got.Past, []DayAmount{{on(2025, 10, 31), usd(20000)}, {on(2025, 11, 30), usd(20000)}, {on(2025, 12, 31), usd(25000)},
		{on(2026, 1, 31), usd(22000)}, {on(2026, 2, 28), usd(23000)}, {on(2026, 3, 18), usd(23000)}})
	// October asked for $1,200 in nine months and got $200. It waited in November. December, January
	// and February asked for more than they got.
	if got.MonthsMet != 1 || got.Months != 4 {
		t.Errorf("met %d of %d", got.MonthsMet, got.Months)
	}
	var kinds []EntryKind
	var amounts []int64
	for _, e := range got.Entries {
		kinds, amounts = append(kinds, e.Kind), append(amounts, e.Amount.Amount)
	}
	same(t, "entries", kinds, []EntryKind{EntryBack, EntryOut, EntryBefore})
	same(t, "amounts", amounts, []int64{1000, -3000, 5000})
	if got.Expected == 0 {
		t.Error("it is as old as its first month")
	}
}

func TestAGoalThatWaits(t *testing.T) {
	goal := wish("trip", on(2026, 6, 30))
	goal.PausedUntil = on(2026, 5, 10)
	goal.BudgetIDs = []string{"b"}
	f, area := household(t, goal)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "b", Name: "Trips", CategoryID: "home", Limit: usd(100), Period: domain.PeriodMonthly},
		domain.Budget{ID: "c", Name: "Fun", CategoryID: "car", Limit: usd(100), Period: domain.PeriodMonthly, LinkedGoalID: "trip"})
	got, err := area.Goal(t.Context(), "trip")
	ok(t, err)
	same(t, "until", got.PausedUntil, on(2026, 5, 10))
	same(t, "budgets", got.Budgets, []Choice{{"c", "Fun"}, {"b", "Trips"}})
	same(t, "ahead", got.Ahead, []DayAmount{{on(2026, 3, 18), usd(0)}, {on(2026, 3, 31), usd(0)}, {on(2026, 4, 30), usd(0)},
		{on(2026, 5, 31), usd(60000)}, {on(2026, 6, 30), usd(120000)}})
}

func TestAGoalWithMoreThanItsTarget(t *testing.T) {
	_, area := household(t, wish("trip", on(2026, 6, 30), at("savings", 125000)))
	got, err := area.Goal(t.Context(), "trip")
	ok(t, err)
	same(t, "over", got.Over, some(5000))
	if got.Left != nil || !got.Finish.IsZero() || got.Ahead != nil || got.Standing != Reached {
		t.Errorf("got %+v", got)
	}
}

// TestAnAccountThatNoLongerHoldsMoneyForGoals shows what older versions set aside in an account that
// goals cannot use: it is not out of sight, and nothing is free there.
func TestAnAccountThatNoLongerHoldsMoneyForGoals(t *testing.T) {
	f, area := household(t, wish("trip", on(2026, 6, 30), at("fund", 8000)))
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "fund", Name: "Fund", Class: domain.ClassAsset, Type: domain.TypeInvestment, Currency: "USD", OpeningBalance: usd(10000)})
	page, err := area.Page(t.Context(), View{AccountID: "fund"})
	ok(t, err)
	same(t, "places", page.Places, []Place{{AccountID: "fund", Account: "Fund", Amount: kernel.Total{Amount: usd(8000)}, Free: some(0), Goals: []Share{{"trip", "trip", usd(8000)}}}})
	if o := page.Opening; o.Case != InAccount || o.Balance != usd(10000) || !o.Free.IsZero() {
		t.Errorf("got %+v", o)
	}
}

// TestAProposalInAnotherCurrency gives a goal no more than it lacks: 5 euro cents are 1.5 cents, and
// 2 cents would be 7 euro cents.
func TestAProposalInAnotherCurrency(t *testing.T) {
	goal := inSavings(wish("trip", on(2026, 6, 30)), 1)
	goal.TargetAmount, goal.CurrentAmount = money.New(20, "EUR"), money.New(0, "EUR")
	f, area := household(t, goal)
	withEuroAccount(t, f, 0.3)
	same(t, "rounded down", amountsIn(propose(t, area, ProposalAsk{})), map[string]int64{"trip": 1})
}

// TestAnAccountWithoutARate comes last, and says nothing about the needs of a goal.
func TestAnAccountWithoutARate(t *testing.T) {
	f, area := household(t, wish("trip", on(2026, 6, 30)))
	withEuroAccount(t, f, 0)
	got, err := area.Goal(t.Context(), "trip")
	ok(t, err)
	last := got.Holders[len(got.Holders)-1]
	same(t, "last", last, Holder{AccountID: "euro", Account: "Euro", Free: money.New(50000, "EUR")})
}

// TestWhatAPauseChanges tries a pause and an amount before they are saved.
func TestWhatAPauseChanges(t *testing.T) {
	_, area := household(t, wish("trip", time.Time{}))
	for name, c := range map[string]struct {
		ask  OutcomeAsk
		want OutcomeKind
	}{
		"nothing a month": {OutcomeAsk{GoalID: "trip", Monthly: some(0)}, Never},
		"wrong currency":  {OutcomeAsk{GoalID: "trip", Monthly: euros(5)}, ""},
		"ended already":   {OutcomeAsk{GoalID: "trip", PausedUntil: on(2026, 3, 18)}, ""},
		"no part":         {OutcomeAsk{GoalID: "trip", PausedUntil: on(2026, 5, 1)}, ""},
	} {
		got, err := area.Outcome(t.Context(), c.ask)
		ok(t, err)
		same(t, name, got.Kind, c.want)
	}
}

// TestAnAmountToSaveIsRefusedAsSetPlanRefusesIt keeps a form from describing what saving would refuse.
func TestAnAmountToSaveIsRefusedAsSetPlanRefusesIt(t *testing.T) {
	_, area := household(t, wish("trip", time.Time{}))
	for _, amount := range []int64{-1, 0, 1} {
		_, tried := area.Outcome(t.Context(), OutcomeAsk{GoalID: "trip", Monthly: some(amount), ToSave: true})
		_, saved := area.SetPlan(t.Context(), "trip", some(amount))
		if amount > 0 {
			ok(t, tried)
			ok(t, saved)
			continue
		}
		refused(t, tried, "amount "+ProblemMonthly)
		refused(t, saved, "monthly "+ProblemMonthly)
	}
}
