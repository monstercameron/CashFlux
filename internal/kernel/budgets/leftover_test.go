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
	if next := leftover(t, api, ""); !next.Due || next.Found != usd(29000) { // $350, less the $60 that dining is over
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
		if name == budgets.ExcludedPeriod || name == budgets.ExcludedSaving { // February kept its old rhythm/direction and could still be moved.
			b := stored(t, f, "fun-budget")
			if name == budgets.ExcludedPeriod {
				b.PeriodHistory = nil
			} else {
				b.DirectionHistory = nil
			}
			kerneltest.Seed(t, f, kernel.Budgets, b)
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
		b.Direction, b.DirectionHistory, b.Rollover, b.RolloverMode, b.RolloverModeHistory, b.Period, b.Methodology = "", nil, false, domain.RolloverInherit, nil, domain.PeriodMonthly, ""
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

// Report R7-squad-2-3: A savings budget that was not reached must never become
// extra leftover income, and tracking-only budgets must be excluded from pooled
// leftover, sweep, closing, and openPast too.
func TestSavingAndTrackingOnlyBudgetsExcludedFromPooledLeftover(t *testing.T) {
	f := kerneltest.New(t)
	f.Clock.Set(time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC))
	api := budgets.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "rent", Name: "Rent", Kind: domain.KindExpense},
		domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
		domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense},
		domain.Category{ID: "save-cat", Name: "Emergency", Kind: domain.KindExpense},
		domain.Category{ID: "gym", Name: "Gym", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared},
		domain.Account{ID: "sav", Name: "Savings", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared, OpeningBalance: usd(500000), MonthlySavings: usd(30000)},
	)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "b-rent", Name: "Rent", CategoryID: "rent", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(120000)},
		domain.Budget{ID: "b-food", Name: "Food", CategoryID: "food", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(60000)},
		domain.Budget{ID: "b-fun", Name: "Fun", CategoryID: "fun", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(10000)},
		domain.Budget{ID: "b-save", Name: "Emergency savings", CategoryID: "save-cat", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Direction: domain.DirectionSave, Limit: usd(20000)},
		domain.Budget{ID: "b-gym", Name: "Watch gym", CategoryID: "gym", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, TrackingOnly: true, Limit: usd(20000)},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "t-rent", AccountID: "chk", CategoryID: "rent", Date: time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC), Amount: usd(-120000)},
		domain.Transaction{ID: "t-food", AccountID: "chk", CategoryID: "food", Date: time.Date(2026, time.November, 10, 0, 0, 0, 0, time.UTC), Amount: usd(-50000)},
		domain.Transaction{ID: "t-fun", AccountID: "chk", CategoryID: "fun", Date: time.Date(2026, time.November, 12, 0, 0, 0, 0, time.UTC), Amount: usd(-13000)},
		domain.Transaction{ID: "t-gym", AccountID: "chk", CategoryID: "gym", Date: time.Date(2026, time.November, 15, 0, 0, 0, 0, time.UTC), Amount: usd(-5000)},
	)
	savePrefs(t, f, `{"budgetIncomeMode":"fixed","monthlyIncomeMinor":300000,"budgetRolloverLeftover":true}`)

	dec := budgets.View{From: time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2026, time.December, 31, 0, 0, 0, 0, time.UTC)}
	p := page(t, api, dec)
	cl, err := api.Closing(t.Context(), time.Date(2026, time.November, 15, 0, 0, 0, 0, time.UTC), "")
	if err != nil {
		t.Fatal(err)
	}
	if cl.Left.Amount != usd(7000) { // $100 of food, less the $30 that fun is over
		t.Fatalf("November Closing Left = %v, want $70", cl.Left.Amount)
	}
	if p.CarriedIn.Amount != cl.Left.Amount {
		t.Errorf("December CarriedIn = %v, want %v (must match Closing Left and exclude savings budget)", p.CarriedIn.Amount, cl.Left.Amount)
	}
	// 3,000 + 70 = 1,900 budgets + 500 savings + 670 to plan.
	if p.Unassigned == nil || *p.Unassigned != usd(67000) {
		t.Errorf("December Unassigned = %v, want $670", p.Unassigned)
	}

	// An unrated tracking-only budget must not taint Closing, CarriedIn, or Sweep.
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "b-gym-pln", Name: "Watch gym PLN", CategoryID: "gym", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, TrackingOnly: true, Limit: money.New(20000, "PLN")},
	)
	p2 := page(t, api, dec)
	if !p2.CarriedIn.Complete() || p2.CarriedIn.Amount != usd(7000) {
		t.Errorf("unrated tracking-only tainted CarriedIn = %+v, want complete $70", p2.CarriedIn)
	}
	cl2, err := api.Closing(t.Context(), time.Date(2026, time.November, 15, 0, 0, 0, 0, time.UTC), "")
	if err != nil {
		t.Fatal(err)
	}
	if !cl2.Left.Complete() || cl2.Left.Amount != usd(7000) {
		t.Errorf("unrated tracking-only tainted Closing = %+v, want complete $70", cl2.Left)
	}
}

// Report R7-squad-2-4: A raise "from nowhere" that is not spent must not become
// next month's income, while a raise moved from another budget must keep counting
// so the total leftover is conserved.
func TestUnfundedRaiseDoesNotCreateNextMonthIncome(t *testing.T) {
	f := kerneltest.New(t)
	f.Clock.Set(time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC))
	api := budgets.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "transport", Name: "Transportation", Kind: domain.KindExpense},
		domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared},
	)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "transport", Name: "Transportation", CategoryID: "transport", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(130000)},
		domain.Budget{ID: "food", Name: "Food", CategoryID: "food", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(60000)},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "t-dec-t", AccountID: "chk", CategoryID: "transport", Date: time.Date(2026, time.December, 10, 0, 0, 0, 0, time.UTC), Amount: usd(-20000)},
		domain.Transaction{ID: "t-dec-f", AccountID: "chk", CategoryID: "food", Date: time.Date(2026, time.December, 10, 0, 0, 0, 0, time.UTC), Amount: usd(-40000)},
	)
	savePrefs(t, f, `{"budgetIncomeMode":"fixed","monthlyIncomeMinor":300000,"budgetRolloverLeftover":true}`)

	jan := budgets.View{From: time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2027, time.January, 31, 0, 0, 0, 0, time.UTC)}
	decDay := time.Date(2026, time.December, 27, 0, 0, 0, 0, time.UTC)

	before := page(t, api, jan)
	// Dec left: transport $1,100 + food $200 = $1,300.
	if before.CarriedIn.Amount != usd(130000) {
		t.Fatalf("before January CarriedIn = %v, want $1,300", before.CarriedIn.Amount)
	}

	// 1. Raise Transportation by $500 "from nowhere" for December.
	form, err := api.Form(t.Context(), "transport", decDay)
	if err != nil {
		t.Fatal(err)
	}
	rec, err := api.Raise(t.Context(), budgets.Raise{ID: "transport", Stamp: form.Stamp, Day: decDay, Amount: usd(50000)})
	if err != nil {
		t.Fatal(err)
	}
	afterRaise := page(t, api, jan)
	if afterRaise.CarriedIn.Amount != before.CarriedIn.Amount {
		t.Errorf("after unfunded $500 raise, January CarriedIn = %v, want unchanged %v", afterRaise.CarriedIn.Amount, before.CarriedIn.Amount)
	}
	if !reflect.DeepEqual(afterRaise.Unassigned, before.Unassigned) {
		t.Errorf("after unfunded $500 raise, January Unassigned = %v, want unchanged %v", afterRaise.Unassigned, before.Unassigned)
	}
	if _, err := f.Undo(t.Context(), rec); err != nil {
		t.Fatal(err)
	}

	// 2. Move $100 from Food to Transportation for December: total leftover must stay conserved.
	// Food left drops $200 -> $100; Transport left rises $1,100 -> $1,200; total stays $1,300.
	tForm, err := api.Form(t.Context(), "transport", decDay)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := api.Cover(t.Context(), budgets.Cover{
		Day: decDay,
		Moves: []budgets.Move{{
			ToID:  "transport",
			Stamp: tForm.Stamp,
			From:  map[string]money.Money{"food": usd(10000)},
		}},
	}); err != nil {
		t.Fatal(err)
	}
	afterMove := page(t, api, jan)
	if afterMove.CarriedIn.Amount != before.CarriedIn.Amount {
		t.Errorf("after funded $100 move, January CarriedIn = %v, want conserved %v", afterMove.CarriedIn.Amount, before.CarriedIn.Amount)
	}
}

// The flex method shows everybody the page of the household, also under an address that names a member. What is moved
// or skipped there is the household's.
func TestLeftoverUnderFlexIsTheHouseholds(t *testing.T) {
	for _, member := range []string{"ana", "gone"} {
		_, api := withLeftover(t, 100000)
		if _, err := api.SetMethod(t.Context(), budgets.Flex); err != nil {
			t.Fatal(err)
		}
		if was := leftover(t, api, member); !was.Due || !reflect.DeepEqual(was, leftover(t, api, "")) {
			t.Errorf("%s is told %+v", member, was)
		}
		if _, err := api.SkipLeftover(t.Context(), member, date(time.February, 1)); err != nil {
			t.Fatal(err)
		}
		for _, who := range []string{member, ""} {
			if leftover(t, api, who).Due {
				t.Errorf("skipped by %s, and %q is asked again", member, who)
			}
		}
	}
}

// Taking a move back on Activity opens the month again. Until then it is dealt with, also for a budget that joins the
// rule later.
func TestAMoveThatIsTakenBackOpensTheMonth(t *testing.T) {
	f, api := withLeftover(t, 100000)
	rule := budgets.LeftoverRule{On: true, GoalID: "trip", BudgetIDs: []string{"fun-budget"}}
	if _, err := api.SetLeftoverRule(t.Context(), rule); err != nil {
		t.Fatal(err)
	}
	now := leftover(t, api, "")
	moved, err := api.MoveLeftover(t.Context(), budgets.MoveLeftover{Month: now.Month, Amount: now.Amount})
	if err != nil {
		t.Fatal(err)
	}
	rule.BudgetIDs = append(rule.BudgetIDs, "groceries-budget")
	if _, err := api.SetLeftoverRule(t.Context(), rule); err != nil {
		t.Fatal(err)
	}
	if again := leftover(t, api, ""); again.Due {
		t.Errorf("the month is offered a second time: %+v", again)
	}
	reverse(t, f, moved.EntryID)
	if again := leftover(t, api, ""); !again.Due || again.Amount != usd(50000) || setAside(t, f) != 0 {
		t.Errorf("after taking it back: %+v, set aside %d", again, setAside(t, f))
	}
}
