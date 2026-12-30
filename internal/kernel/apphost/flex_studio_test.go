// SPDX-License-Identifier: MIT

package apphost

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/help"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/setup"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/money"
)

// checkStudio holds the figures and lists of Studio, and the figures that an automation can compare, against
// what the page of budgets says of the everyday amount. With another method the budget for food is theirs.
func checkStudio(t *testing.T, h *Host, page budgets.Page) {
	t.Helper()
	list, err := h.Studio.Figures(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	figures := map[string]studio.FigureRow{}
	for _, group := range list.Groups {
		for _, row := range group.Figures {
			figures[row.Name] = row
		}
	}
	form, err := h.Workflows.Form(t.Context(), workflows.Seed{})
	if err != nil {
		t.Fatal(err)
	}
	offered := map[string]bool{}
	for _, one := range form.Figures {
		offered[one.Name] = true
	}
	flex := page.Pool != nil
	for _, field := range []string{"limit", "spent", "remaining", "over", "percent"} {
		for name, want := range map[string]bool{"everyday_" + field: flex, "budget_food_" + field: !flex} {
			if _, listed := figures[name]; listed != want || offered[name] != want {
				t.Errorf("%s: Studio lists it %v, automations %v, want %v", name, listed, offered[name], want)
			}
			check, err := h.Studio.Check(t.Context(), name)
			if err != nil {
				t.Fatal(err)
			}
			if set := want && (!flex || page.Pool.Target.IsPositive()); (check.Value != nil) != set {
				t.Errorf("a formula with %s has the value %+v and the problem %+v", name, check.Value, check.Problem)
			}
		}
	}
	draft := studio.Draft{ID: "all", Title: "Budgets", Kind: studio.Records, List: studio.List{Of: studio.Budgets, Rows: 5}}
	shown, err := h.Studio.Preview(t.Context(), draft, studio.View{})
	if err != nil || shown.Trouble != nil {
		t.Fatal(shown.Trouble, err)
	}
	if !flex {
		if len(shown.Rows) != 1 || shown.Rows[0].Title != "Food" {
			t.Errorf("the list of budgets has %+v", shown.Rows)
		}
		return
	}
	pool := page.Pool
	if !pool.Target.IsPositive() {
		if len(shown.Rows) != 0 || figures["remaining_discretionary"].Value != nil || figures["budgets"].Value.Hundredths != 0 {
			t.Errorf("without an amount Studio has %+v, %+v left of %+v budgets", shown.Rows, figures["remaining_discretionary"].Value, figures["budgets"].Value)
		}
		return
	}
	if len(shown.Rows) != 1 || shown.Rows[0].ID != budgets.EverydayID || *shown.Rows[0].Amount != pool.Spent || *shown.Rows[0].Of != pool.Target || shown.Rows[0].Used != pool.Percent {
		t.Errorf("the list of budgets has %+v, want %v of %v", shown.Rows, pool.Spent, pool.Target)
	}
	if !slices.Equal(shown.Missing, pool.Missing) {
		t.Errorf("the list of budgets is without %v, want %v", shown.Missing, pool.Missing)
	}
	over := max(pool.Spent.Amount-pool.Target.Amount, 0)
	for name, want := range map[string]int64{"everyday_limit": pool.Target.Amount, "everyday_spent": pool.Spent.Amount, "everyday_remaining": pool.Left.Amount,
		"everyday_over": over, "remaining_discretionary": max(pool.Left.Amount, 0)} {
		row := figures[name]
		if row.Value == nil || row.Value.Money.Amount != want {
			t.Errorf("%s is %+v, want %d", name, row.Value, want)
		}
		// Francs on top change neither the amount nor that nothing is left.
		if name != "everyday_limit" && (name != "remaining_discretionary" || want > 0) && !slices.Equal(row.Missing, pool.Missing) {
			t.Errorf("%s is without %v, want %v", name, row.Missing, pool.Missing)
		}
	}
	if figures["budgets"].Value.Hundredths != 100 {
		t.Errorf("Studio counts %+v budgets", figures["budgets"].Value)
	}
}

// A budget for food is there and the everyday amount is not: in the flex method the first budget is still to be
// set, on every page that counts the first steps, and no page names the budget for food.
func TestUnderFlexNoPageSpeaksOfASingleBudget(t *testing.T) {
	now := utcOn(2026, 3, 20).Add(12 * time.Hour)
	h, _, _ := openLoanApp(t, func() time.Time { return now }, []domain.Account{{
		ID: "chk", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeChecking,
		Currency: "USD", OpeningBalance: money.New(5000_00, "USD"),
	}}, nil, nil)
	if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "seed", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return errors.Join(
			kernel.Put(tx, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense, CategoryClass: domain.ClassFlex}),
			kernel.Put(tx, kernel.Categories, domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense, CategoryClass: domain.ClassFlex}),
			kernel.Put(tx, kernel.Goals, domain.Goal{ID: "trip", Name: "Trip", OwnerID: domain.GroupOwnerID, TargetAmount: money.New(900_00, "USD")}),
			kernel.Put(tx, kernel.Recurring, domain.Recurring{ID: "box", Label: "Food box", Amount: money.New(-40_00, "USD"), Cadence: domain.CadenceMonthly,
				NextDue: utcOn(2026, 4, 1), AccountID: "chk", CategoryID: "food"}),
			kernel.Put(tx, kernel.Budgets, domain.Budget{ID: "fun", Name: "Fun", CategoryID: "fun", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
				Period: domain.PeriodMonthly, Limit: money.New(80_00, "USD")}),
			kernel.Put(tx, kernel.Budgets, domain.Budget{ID: "food", Name: "Food", CategoryID: "food", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, LinkedGoalID: "trip",
				Period: domain.PeriodMonthly, Limit: money.New(100_00, "USD"), RecurringCover: &domain.RecurringCover{AmountMinor: 10_00, Sources: []domain.CoverShare{{BudgetID: "fun", Weight: 1}}}}))
	}}); err != nil {
		t.Fatal(err)
	}
	speaks := func(method budgets.Method, set, named bool) {
		t.Helper()
		if _, err := h.Budgets.SetMethod(t.Context(), method); err != nil {
			t.Fatal(err)
		}
		home, errA := h.Dashboard.Page(t.Context(), dashboard.View{})
		helps, errB := h.Help.Page(t.Context())
		steps, errC := h.Setup.Page(t.Context(), setup.View{})
		goal, errD := h.Goals.Goal(t.Context(), "trip")
		bills, errE := h.Recurring.Page(t.Context(), recurring.View{})
		detail, errF := h.Categories.Category(t.Context(), "food")
		if err := errors.Join(errA, errB, errC, errD, errE, errF); err != nil {
			t.Fatal(err)
		}
		if home.Setup.Budget != set || slices.Contains(steps.Ahead, setup.FirstBudget) == set {
			t.Errorf("%s: the first budget is set: Home %v, Setup is still ahead with %v, want %v", method, home.Setup.Budget, steps.Ahead, set)
		}
		for _, step := range helps.Steps {
			if step.ID == help.StepBudget && step.Done != set {
				t.Errorf("%s: Help says the budget is set %v, want %v", method, step.Done, set)
			}
		}
		if home.Tiles.Budgets.Everyday != (method == budgets.Flex) {
			t.Errorf("%s: Home speaks of the everyday amount %v", method, home.Tiles.Budgets.Everyday)
		}
		if got := slices.Contains(goal.Budgets, goals.Choice{ID: "food", Name: "Food"}); got != named {
			t.Errorf("%s: the goal names the budget %v, want %v", method, got, named)
		}
		at := slices.IndexFunc(bills.Items, func(i recurring.Item) bool { return i.ID == "box" })
		if got := slices.Contains(bills.Items[at].Budgets, recurring.Choice{ID: "food", Name: "Food"}); got != named {
			t.Errorf("%s: Bills names the budget %v, want %v", method, got, named)
		}
		if !detail.Budgeted {
			t.Errorf("%s: a budget is offered for a category that has a plan", method)
		}
	}
	covered := func(want int64) {
		t.Helper()
		if _, err := h.Budgets.ApplyStandingCovers(t.Context()); err != nil {
			t.Fatal(err)
		}
		got, err := kernel.Query(t.Context(), h.Kernel, func(r kernel.Reader) (domain.Budget, error) {
			b, _, err := kernel.Get(r, kernel.Budgets, "food")
			return b, err
		})
		if err != nil {
			t.Fatal(err)
		}
		if start := utcOn(2026, 3, 1); got.PeriodBoost(start) != want {
			t.Errorf("the budget for food got %d more, want %d", got.PeriodBoost(start), want)
		}
	}
	speaks(budgets.Flex, false, false)
	covered(0)
	if _, err := h.Budgets.SetFlexAmount(t.Context(), budgets.FlexAmount{Day: now, Amount: money.New(300_00, "USD"), ForGood: true}); err != nil {
		t.Fatal(err)
	}
	speaks(budgets.Flex, true, false)
	speaks(budgets.Envelope, true, true)
	covered(10_00)
}
