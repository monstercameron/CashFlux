// SPDX-License-Identifier: MIT

package apphost

import (
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// payoffHouse has a loan of $5,000.00 with a bill of $500.00 on the 15th that a budget counts, and goals.
func payoffHouse(t *testing.T, now *time.Time, goals ...domain.Goal) *Host {
	t.Helper()
	budget := func(id, category string, limit int64) domain.Budget {
		return domain.Budget{ID: id, Name: id, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, CategoryID: category, Period: domain.PeriodMonthly, Limit: money.New(limit, "USD")}
	}
	h := debtHouse(t, now, store.Dataset{
		Categories: []domain.Category{{ID: "car", Name: "Car", Kind: domain.KindExpense}, {ID: "home", Name: "Home", Kind: domain.KindExpense}},
		Budgets:    []domain.Budget{budget("car", "car", 700_00), budget("home", "home", 100_00)},
		Recurring: []domain.Recurring{{ID: "bill", Label: "Car payment", Amount: money.New(-500_00, "USD"), Cadence: domain.CadenceMonthly,
			NextDue: utcOn(2026, 3, 15), AccountID: "chk", PaysAccountID: "loan", CategoryID: "car"}},
		Goals: goals,
	})
	// The two budgets are all that comes in.
	if _, err := h.Budgets.SetIncome(t.Context(), budgets.Income{Kind: budgets.FixedIncome, Fixed: money.New(800_00, "USD")}); err != nil {
		t.Fatal(err)
	}
	return h
}

func payoffGoal(id string, change func(*domain.Goal)) domain.Goal {
	g := domain.Goal{ID: id, Name: id, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, CategoryID: "car", AccountID: "loan",
		TargetAmount: money.New(5000_00, "USD"), CurrentAmount: money.New(0, "USD")}
	change(&g)
	return g
}

func budgetPage(t *testing.T, h *Host, from, to time.Time) budgets.Page {
	t.Helper()
	page, err := h.Budgets.Page(t.Context(), budgets.View{From: from, To: to})
	if err != nil {
		t.Fatal(err)
	}
	return page
}

// byGoals is an extra amount that only Goals knows, because the debt bears interest.
const byGoals = -1

// What the bill of a debt pays counts once: a goal for the same debt adds only what Goals calls extra, in the
// year, in this month and in one ahead, with every method. The year added the bill and all that the goal gets.
func TestBudgetsCountTheBillAndTheGoalOfADebtOnce(t *testing.T) {
	for name, c := range map[string]struct {
		goals []domain.Goal
		extra int64 // a month on top of the bill, for all goals together
	}{
		"by a day":           {[]domain.Goal{payoffGoal("g", func(g *domain.Goal) { g.TargetDate = utcOn(2026, 9, 1) })}, byGoals},
		"with an amount":     {[]domain.Goal{payoffGoal("g", func(g *domain.Goal) { g.MonthlyContribution = money.New(650_00, "USD") })}, 150_00},
		"less than the bill": {[]domain.Goal{payoffGoal("g", func(g *domain.Goal) { g.MonthlyContribution = money.New(100_00, "USD") })}, 0},
		"linked to the budget": {[]domain.Goal{payoffGoal("g", func(g *domain.Goal) {
			g.CategoryID, g.BudgetIDs, g.MonthlyContribution = "", []string{"car"}, money.New(650_00, "USD")
		})}, 150_00},
		"a sinking fund":        {[]domain.Goal{payoffGoal("g", func(g *domain.Goal) { g.IsSinkingFund, g.MonthlyContribution = true, money.New(650_00, "USD") })}, 150_00},
		"two for the same debt": {[]domain.Goal{payoffGoal("g", func(g *domain.Goal) { g.MonthlyContribution = money.New(600_00, "USD") }), payoffGoal("h", func(g *domain.Goal) { g.MonthlyContribution = money.New(650_00, "USD") })}, 150_00},
	} {
		t.Run(name, func(t *testing.T) {
			var now time.Time
			without := payoffHouse(t, &now)
			h := payoffHouse(t, &now, c.goals...)
			next, last := utcOn(2026, 4, 1), utcOn(2026, 4, 30)
			for _, method := range []budgets.Method{budgets.Simple, budgets.ZeroBased, budgets.Envelope, budgets.Flex} {
				for _, host := range []*Host{without, h} {
					if _, err := host.Budgets.SetMethod(t.Context(), method); err != nil {
						t.Fatal(err)
					}
				}
				home, err := h.Dashboard.Page(t.Context(), dashboard.View{})
				if err != nil {
					t.Fatal(err)
				}
				extra := c.extra
				if len(c.goals) == 1 {
					goal, err := h.Goals.Goal(t.Context(), "g")
					if err != nil {
						t.Fatal(err)
					}
					if extra = 0; goal.Extra != nil {
						extra = goal.Extra.Amount
					}
				}
				if extra != c.extra && c.extra != byGoals || c.extra == byGoals && extra == 0 {
					t.Fatalf("%s: Goals asks for %d beyond the bill, want %d", method, extra, c.extra)
				}
				this, ahead, plain := budgetPage(t, h, time.Time{}, time.Time{}), budgetPage(t, h, next, last), budgetPage(t, without, next, last)
				if this.Goals.Amount.Amount != extra || home.Spendable.Goals.Amount.Amount != extra || ahead.Goals.Amount.Amount != extra {
					t.Errorf("%s: March asks for %v, Home for %v and April for %v, want %d", method, this.Goals.Amount, home.Spendable.Goals.Amount, ahead.Goals.Amount, extra)
				}
				if want := extra; slices.ContainsFunc(c.goals, func(g domain.Goal) bool { return g.IsSinkingFund }) && (this.Funds.Amount.Amount != want || ahead.Funds.Amount.Amount != want) {
					t.Errorf("%s: the fund asks for %v and %v, want %d", method, this.Funds.Amount, ahead.Funds.Amount, want)
				}
				if ahead.Planned.Amount != plain.Planned.Amount || (ahead.Unassigned == nil) != (plain.Unassigned == nil) || ahead.Unassigned != nil && *ahead.Unassigned != *plain.Unassigned {
					t.Errorf("%s: with the goal the plan is %v and %v is left; without it %v and %v", method, ahead.Planned.Amount, ahead.Unassigned, plain.Planned.Amount, plain.Unassigned)
				}
				year, err := h.Budgets.Year(t.Context(), 2026, "")
				if err != nil {
					t.Fatal(err)
				}
				for m := 3; m < 6; m++ {
					if got := year.Months[m].Expected.Amount; got != 500_00+extra {
						t.Errorf("%s: %s expects %d, want the bill of 50000 and %d", method, time.Month(m+1), got, extra)
					}
				}
			}
		})
	}
}

// A yearly bill that a budget puts money aside for has a goal that saves for the same bill. Without a budget
// for it the goal has to be asked for.
func TestAGoalForABillIsNoMoreThanItsBudgetPutsAside(t *testing.T) {
	var now time.Time
	insurance := domain.Recurring{ID: "ins", Label: "Insurance", Amount: money.New(-1200_00, "USD"), Cadence: domain.CadenceYearly,
		NextDue: utcOn(2027, 2, 20), AccountID: "chk", CategoryID: "home", SmoothIntoBudgets: true}
	h := payoffHouse(t, &now)
	put(t, h, kernel.Recurring, insurance)
	for _, ahead := range []bool{false, true} {
		from, to := time.Time{}, time.Time{}
		if ahead {
			from, to = utcOn(2026, 5, 1), utcOn(2026, 5, 31)
		}
		page := budgetPage(t, h, from, to)
		if page.Goals.Amount.Amount != 0 || page.Funds.Amount.Amount != 0 {
			t.Errorf("ahead %t: goals ask for %v and funds for %v beside the budget that holds it", ahead, page.Goals.Amount, page.Funds.Amount)
		}
		if slices.ContainsFunc(page.Concerns, func(c budgets.Concern) bool { return c.Kind == budgets.FundsShort }) {
			t.Errorf("ahead %t: the page says that saving for yearly bills needs more, and the budget holds all of it", ahead)
		}
	}
	form, err := h.Budgets.Form(t.Context(), "home", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Budgets.Remove(t.Context(), "home", form.Stamp); err != nil {
		t.Fatal(err)
	}
	for _, month := range []time.Month{3, 5} {
		page := budgetPage(t, h, utcOn(2026, month, 1), utcOn(2026, month+1, 1).AddDate(0, 0, -1))
		if page.Goals.Amount.Amount != 100_00 || page.Funds.Amount.Amount != 100_00 {
			t.Errorf("%s without a budget: goals ask for %v and funds for %v, want $100", month, page.Goals.Amount, page.Funds.Amount)
		}
	}
}

// Random goals for the same debt, also paused ones: Budgets asks for the same in a month as its year
// does, for next month that is the most any goal of the debt gets beyond the bill, and for this one what Home says.
func TestRandomDebtGoalsAskOnceOnEveryPage(t *testing.T) {
	t.Parallel()
	for seed := range uint64(40) {
		random := rand.New(rand.NewPCG(seed, 5))
		var now time.Time
		var goals []domain.Goal
		for i := range 1 + random.IntN(3) {
			goals = append(goals, payoffGoal(string(rune('a'+i)), func(g *domain.Goal) {
				g.TargetAmount = money.New(1000_00+random.Int64N(4000_00), "USD")
				switch random.IntN(3) {
				case 0:
					g.TargetDate = utcOn(2026, time.Month(5+random.IntN(20)), 1)
				case 1:
					g.TargetDate, g.MonthlyContribution = utcOn(2026, time.Month(5+random.IntN(20)), 1), money.New(1+random.Int64N(900_00), "USD")
				default:
					g.MonthlyContribution = money.New(1+random.Int64N(900_00), "USD")
				}
				if random.IntN(4) == 0 {
					g.PausedUntil = utcOn(2026, time.Month(4+random.IntN(12)), 1+random.IntN(28))
				}
			}))
		}
		h := payoffHouse(t, &now, goals...)
		now = utcOn(2026, 3, 1+random.IntN(31)).Add(12 * time.Hour)
		home, err := h.Dashboard.Page(t.Context(), dashboard.View{})
		if err != nil {
			t.Fatal(err)
		}
		if this := budgetPage(t, h, time.Time{}, time.Time{}); this.Goals.Amount != home.Spendable.Goals.Amount {
			t.Errorf("seed %d: Budgets asks for %v this month and Home for %v", seed, this.Goals.Amount, home.Spendable.Goals.Amount)
		}
		var next int64
		ends := false // a goal has its target by April, so that month asks for no more than the rest
		for _, g := range goals {
			goal, err := h.Goals.Goal(t.Context(), g.ID)
			if err != nil {
				t.Fatal(err)
			}
			if goal.Extra != nil && !g.PausedUntil.After(utcOn(2026, 4, 30)) {
				next = max(next, goal.Extra.Amount)
			}
			ends = ends || !goal.Finish.IsZero() && !goal.Finish.After(utcOn(2026, 4, 30))
		}
		for _, in := range []int{2026, 2027} {
			year, err := h.Budgets.Year(t.Context(), in, "")
			if err != nil {
				t.Fatal(err)
			}
			for m := year.Ahead; m < 12; m++ {
				first := utcOn(in, 1, 1).AddDate(0, m, 0)
				page, extra := budgetPage(t, h, first, first.AddDate(0, 1, -1)), year.Months[m].Expected.Amount-500_00
				if page.Goals.Amount.Amount != extra {
					t.Errorf("seed %d, %s: the month asks for %v beyond the bill and the year for %d", seed, first.Format("2006-01"), page.Goals.Amount, extra)
				}
				if in == 2026 && m == 3 && (extra > next || extra != next && !ends) {
					t.Errorf("seed %d: April asks for %d and Goals for %d, ends %t", seed, extra, next, ends)
				}
			}
		}
	}
}
