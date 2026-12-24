// SPDX-License-Identifier: MIT

package budgets_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// withLeftover is the household in which February left 400 for groceries, and 100 for fun, and
// where a savings account holds saved.
func withLeftover(t *testing.T, saved int64) (*kerneltest.Fixture, budgets.API) {
	t.Helper()
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "savings", Name: "Savings", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(saved)})
	kerneltest.Seed(t, f, kernel.Transactions, spend("t0", "dining", date(time.February, 1), 100))
	kerneltest.Seed(t, f, kernel.Goals,
		domain.Goal{ID: "trip", Name: "Trip", AccountID: "savings", TargetAmount: usd(500000), CurrentAmount: usd(0)},
		domain.Goal{ID: "old", Name: "Old", Archived: true, TargetAmount: usd(1), CurrentAmount: usd(0)})
	rule := budgets.LeftoverRule{On: true, GoalID: "trip", BudgetIDs: []string{"groceries-budget", "fun-budget"}}
	if _, err := api.SetLeftoverRule(t.Context(), rule); err != nil {
		t.Fatal(err)
	}
	return f, api
}

func leftover(t *testing.T, api budgets.API, member string) budgets.Leftover {
	t.Helper()
	got, err := api.Leftover(t.Context(), member)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func setAside(t *testing.T, f *kerneltest.Fixture) int64 {
	t.Helper()
	var sum int64
	for _, goal := range kerneltest.All(t, f, kernel.Goals) {
		for _, a := range goal.Allocations {
			sum += a.Amount.Amount
		}
	}
	return sum
}

func TestLeftoverMovesOnce(t *testing.T) {
	f, api := withLeftover(t, 100000)
	now := leftover(t, api, "")
	if !now.Due || now.Amount != usd(50000) || now.Found != usd(50000) || !now.Month.Equal(date(time.February, 1)) {
		t.Fatalf("got %+v", now)
	}
	if want := []budgets.Choice{{ID: "trip", Name: "Trip"}}; !reflect.DeepEqual(now.Goals, want) {
		t.Errorf("goals %v", now.Goals)
	}
	move := budgets.MoveLeftover{Month: now.Month, Amount: now.Amount}
	if _, err := api.MoveLeftover(t.Context(), move); err != nil {
		t.Fatal(err)
	}
	if got := setAside(t, f); got != 50000 {
		t.Errorf("set aside %d", got)
	}
	if again := leftover(t, api, ""); again.Due {
		t.Errorf("offered again: %+v", again)
	}
	if _, err := api.MoveLeftover(t.Context(), move); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("moved twice: %v", err)
	}
	// The other members share these budgets, so there is nothing left for them either.
	if other := leftover(t, api, "ana"); other.Due {
		t.Errorf("offered to a member: %+v", other)
	}
	f.Clock.Set(kerneltest.Now.AddDate(0, 1, 0))
	if next := leftover(t, api, ""); !next.Due || next.Found != usd(35000) {
		t.Errorf("the next month: %+v", next)
	}
}

// A move that cannot be saved leaves nothing behind, so it can be tried again.
func TestLeftoverMovesCompletely(t *testing.T) {
	f, api := withLeftover(t, 100000)
	now := leftover(t, api, "")
	before := f.Store.Dump()
	f.Store.FailCommits(errors.New("disk full"))
	if _, err := api.MoveLeftover(t.Context(), budgets.MoveLeftover{Month: now.Month, Amount: now.Amount}); err == nil {
		t.Fatal("no error")
	}
	f.Store.FailCommits(nil)
	if !reflect.DeepEqual(before, f.Store.Dump()) || !leftover(t, api, "").Due {
		t.Error("something was saved")
	}
}

func TestLeftoverIsLimitedByTheAccount(t *testing.T) {
	_, api := withLeftover(t, 12000)
	now := leftover(t, api, "")
	if !now.Due || now.Amount != usd(12000) || now.Found != usd(50000) {
		t.Fatalf("got %+v", now)
	}
	if _, err := api.MoveLeftover(t.Context(), budgets.MoveLeftover{Month: now.Month, Amount: now.Amount}); err != nil {
		t.Error(err)
	}

	f, api := withLeftover(t, 0)
	now = leftover(t, api, "")
	if !now.Due || !now.Amount.IsZero() {
		t.Fatalf("got %+v", now)
	}
	_, err := api.MoveLeftover(t.Context(), budgets.MoveLeftover{Month: now.Month, Amount: now.Amount})
	if got := codes(err); !slices.Equal(got, []string{budgets.ProblemNoRoom}) {
		t.Errorf("got %v", got)
	}
	for _, goal := range []domain.Goal{
		{ID: "trip", Name: "Trip", TargetAmount: usd(1), CurrentAmount: usd(0)},
		{ID: "trip", Name: "Trip", Archived: true, TargetAmount: usd(1), CurrentAmount: usd(0)},
	} {
		kerneltest.Seed(t, f, kernel.Goals, goal)
		if now := leftover(t, api, ""); !now.Due || !now.Amount.IsZero() {
			t.Errorf("a goal that takes no money: %+v", now)
		}
	}
}

func TestLeftoverOfOtherCurrencies(t *testing.T) {
	f, api := withLeftover(t, 100000)
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "trip", Name: "Trip", AccountID: "savings", TargetAmount: usd(500000), CurrentAmount: usd(0),
		Allocations: []domain.GoalAllocation{{AccountID: "savings", Amount: money.New(1, "CHF")}}})
	if _, err := api.Leftover(t.Context(), ""); !slices.Equal(codes(err), []string{budgets.ProblemLeftoverRate}) {
		t.Errorf("money set aside without a rate: %v", err)
	}
	b := stored(t, f, "fun-budget")
	b.Limit.Currency = "CHF"
	kerneltest.Seed(t, f, kernel.Budgets, b)
	if _, err := api.Leftover(t.Context(), ""); !slices.Equal(codes(err), []string{budgets.ProblemLeftoverRate}) {
		t.Errorf("a budget without a rate: %v", err)
	}
}

func TestSkipLeftover(t *testing.T) {
	_, api := withLeftover(t, 100000)
	if _, err := api.SkipLeftover(t.Context(), "ana", date(time.February, 1)); err != nil {
		t.Fatal(err)
	}
	if leftover(t, api, "ana").Due {
		t.Error("still offered to the member who skipped it")
	}
	if !leftover(t, api, "").Due {
		t.Error("no longer offered to the household")
	}
	if _, err := api.SkipLeftover(t.Context(), "", date(time.February, 1)); err != nil || leftover(t, api, "").Due {
		t.Errorf("still offered to the household: %v", err)
	}
}

func TestLeftoverRule(t *testing.T) {
	f, api := withLeftover(t, 100000)
	for name, change := range map[string]func(*budgets.Form){
		budgets.ExcludedSaving:    func(d *budgets.Form) { d.Saving = true },
		budgets.ExcludedCarryOver: func(d *budgets.Form) { d.CarryOver = true },
		budgets.ExcludedPeriod:    func(d *budgets.Form) { d.Period = budgets.Weekly },
		budgets.ExcludedEnvelope:  func(d *budgets.Form) { d.Method = budgets.Envelope },
	} {
		before := form(t, api, "fun-budget", time.Time{})
		changed := before
		change(&changed)
		if _, err := api.Edit(t.Context(), budgets.Edit{Draft: changed.Draft, Stamp: before.Stamp}); err != nil {
			t.Fatal(err)
		}
		now := leftover(t, api, "")
		i := slices.IndexFunc(now.Budgets, func(b budgets.LeftoverBudget) bool { return b.ID == "fun-budget" })
		if now.Budgets[i].Excluded != name || now.Found != usd(40000) {
			t.Errorf("%s: %+v", name, now)
		}
		if _, err := api.SetLeftoverRule(t.Context(), now.Rule); err != nil {
			t.Fatal(err)
		}
		if got := leftover(t, api, "").Rule.BudgetIDs; !slices.Equal(got, []string{"groceries-budget"}) {
			t.Errorf("%s: the rule keeps %v", name, got)
		}
		b := stored(t, f, "fun-budget")
		b.Direction, b.Rollover, b.Period, b.Methodology = "", false, domain.PeriodMonthly, ""
		kerneltest.Seed(t, f, kernel.Budgets, b)
	}
	for _, goal := range []string{"", "old", "gone"} {
		if _, err := api.SetLeftoverRule(t.Context(), budgets.LeftoverRule{On: true, GoalID: goal}); !slices.Equal(codes(err), []string{budgets.ProblemGoal}) {
			t.Errorf("goal %q: %v", goal, err)
		}
	}
	if _, err := api.SetLeftoverRule(t.Context(), budgets.LeftoverRule{}); err != nil || leftover(t, api, "").Due {
		t.Errorf("switching off: %v", err)
	}
}

func TestLeftoverCarriedAsPool(t *testing.T) {
	f, api := withLeftover(t, 100000)
	savePrefs(t, f, `{"budgetRolloverLeftover":true}`)
	if now := leftover(t, api, ""); now.Due || !now.CarriedAsPool {
		t.Errorf("got %+v", now)
	}
}

// A budget made this month had no money last month.
func TestLeftoverIgnoresNewBudgets(t *testing.T) {
	_, api := withLeftover(t, 100000)
	if _, err := api.Add(t.Context(), draft("travel", 90000)); err != nil {
		t.Fatal(err)
	}
	rule := leftover(t, api, "").Rule
	rule.BudgetIDs = append(rule.BudgetIDs, "travel-budget")
	if _, err := api.SetLeftoverRule(t.Context(), rule); err != nil {
		t.Fatal(err)
	}
	if now := leftover(t, api, ""); now.Found != usd(50000) {
		t.Errorf("got %+v", now)
	}
}

// Moving leftover money to a goal records a contribution on today's date so this month's part is not asked
// for again (#853).
func TestLeftoverRecordsGoalContribution(t *testing.T) {
	f, api := withLeftover(t, 100000)
	trip := domain.Goal{ID: "trip", Name: "Trip", AccountID: "savings", TargetAmount: usd(500000), CurrentAmount: usd(0),
		TargetDate: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)}
	kerneltest.Seed(t, f, kernel.Goals, trip)
	now := leftover(t, api, "")
	if _, err := api.MoveLeftover(t.Context(), budgets.MoveLeftover{Month: now.Month, Amount: now.Amount}); err != nil {
		t.Fatal(err)
	}
	var saved domain.Goal
	for _, g := range kerneltest.All(t, f, kernel.Goals) {
		if g.ID == "trip" {
			saved = g
		}
	}
	if len(saved.Contributions) != 1 {
		t.Fatalf("contributions = %+v, want 1 entry", saved.Contributions)
	}
	c := saved.Contributions[0]
	if c.AccountID != "savings" || c.Amount != usd(50000) || !dateutil.CalendarDayUTC(c.At).Equal(dateutil.CalendarDayUTC(kerneltest.Now)) || c.ID == "" {
		t.Errorf("contribution = %+v", c)
	}
	plan, err := goalplan.Of(saved, currency.Rates{Base: "USD"}, kerneltest.Now)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Part == nil || *plan.Part != usd(50000) || !plan.Needs.IsZero() {
		t.Errorf("plan part=%v needs=%v, want part $500 needs $0", plan.Part, plan.Needs)
	}

	// Also when the goal already has an allocation in that account and a member moves leftover.
	f2, api2 := withLeftover(t, 100000)
	kerneltest.Seed(t, f2, kernel.Goals, domain.Goal{
		ID: "trip", Name: "Trip", AccountID: "savings", TargetAmount: usd(500000), CurrentAmount: usd(0),
		Allocations: []domain.GoalAllocation{{AccountID: "savings", Amount: usd(10000)}},
	})
	now2 := leftover(t, api2, "ana")
	if _, err := api2.MoveLeftover(t.Context(), budgets.MoveLeftover{MemberID: "ana", Month: now2.Month, Amount: now2.Amount}); err != nil {
		t.Fatal(err)
	}
	for _, g := range kerneltest.All(t, f2, kernel.Goals) {
		if g.ID == "trip" && (len(g.Contributions) != 1 || g.Contributions[0].ID != "budgets:leftover:2026-02:ana" || g.Contributions[0].Amount != usd(50000)) {
			t.Errorf("member leftover contribution = %+v", g.Contributions)
		}
	}
}
