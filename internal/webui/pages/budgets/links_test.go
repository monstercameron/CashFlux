// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package budgets_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// Report R7-specialist-9-4: "5 open to-dos" in a budget drawer must link to
// /todo?budget=<id> (not /todo?about=budget:<id>) so To-do filters to that budget.
func TestBudgetOpenToDosLinkUsesBudgetQueryParam(t *testing.T) {
	app, api := household(t)
	var tasks []domain.Task
	for i := 1; i <= 5; i++ {
		tasks = append(tasks, domain.Task{
			ID: fmt.Sprintf("t-food-%d", i), Title: fmt.Sprintf("Food task %d", i),
			Status: domain.StatusOpen, RelatedType: domain.RelatedBudget, RelatedID: "food",
		})
	}
	tasks = append(tasks, domain.Task{ID: "t-other", Title: "Pay card", Status: domain.StatusOpen})
	kerneltest.Seed(t, app.Fixture, kernel.Tasks, tasks...)

	s := open(t, app, api, "/budgets?open=food")
	s.WaitFor("open to-dos link", has(s, "5 open to-dos"))
	if href, _ := s.Find("link", "5 open to-dos").Attr("href"); href != "/todo?budget=food" {
		t.Errorf("open to-dos href = %q, want /todo?budget=food", href)
	}
}

// Report R7-specialist-9-5: "Sort them" under "No budget counts this" must carry
// the viewed month (and member when chosen) so Transactions opens the same slice.
func TestSortThemCarriesMonthAndMember(t *testing.T) {
	app, api := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Members, domain.Member{ID: "ann", Name: "Ann"})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "feb-uncat", AccountID: "checking", Date: date(2, 14), Payee: "Corner shop", Amount: usd(-5997), MemberIDs: []string{"ann"}},
	)

	s := open(t, app, api, "/budgets?month=2026-02")
	s.WaitFor("february sort link", has(s, "Without a category", "$72.31", "Sort them"))
	if href, _ := s.Find("link", "Sort them").Attr("href"); href != "/transactions?category=none&month=2026-02" {
		t.Errorf("Feb Sort them href = %q, want /transactions?category=none&month=2026-02", href)
	}

	s2 := open(t, app, api, "/budgets?month=2026-02&member=ann")
	s2.WaitFor("february member sort link", has(s2, "Without a category", "Sort them"))
	if href, _ := s2.Find("link", "Sort them").Attr("href"); href != "/transactions?category=none&member=ann&month=2026-02" {
		t.Errorf("Feb+member Sort them href = %q, want /transactions?category=none&member=ann&month=2026-02", href)
	}
}

// Report specialist-8 L-2: opening "Plan <month>" without any budgets or spending
// offers an "Add budget" button right in the empty state.
func TestEmptyPlanDrawerOffersAddBudget(t *testing.T) {
	app := webuitest.New(t)
	api := budgets.New(app.Kernel)
	s := open(t, app, api, "/budgets?month=2027-01&open=plan")
	s.WaitFor("empty plan drawer with Add budget", has(s, "There is no spending to plan from yet", "Add budget"))
	inDrawer(s, "Add budget")
	s.WaitFor("add budget form opened", has(s, "What is it for?"))
}

// Report specialist-8 L-3: when setup already entered a paycheck, Rules offers it as a starting income.
func TestRulesOffersPaycheckAsStartingIncome(t *testing.T) {
	app := webuitest.New(t)
	kerneltest.Seed(t, app.Fixture, kernel.Recurring,
		domain.Recurring{ID: "pay", Label: "Paycheck", Amount: usd(240000), Cadence: domain.CadenceMonthly},
		domain.Recurring{ID: "abroad", Label: "Zloty gig", Amount: money.New(10000, "PLN"), Cadence: domain.CadenceMonthly},
	)
	api := budgets.New(app.Kernel)
	s := open(t, app, api, "/budgets?open=rules")
	s.WaitFor("paycheck offer", has(s, "From your paychecks", "$2,400.00", "Without PLN", "Use this amount"))
	inDrawer(s, "Use this amount")
	s.WaitFor("fixed income saved", func() bool {
		r, err := api.Rules(t.Context())
		return err == nil && r.Income.Kind == budgets.FixedIncome && r.Income.Fixed == usd(240000)
	})
}

// The page of one member says what came in for them, and leads to the plan for the income of the household.
func TestThePageOfOneMemberLeadsToTheWholePlan(t *testing.T) {
	app, api := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Members, domain.Member{ID: "ann", Name: "Ann"}, domain.Member{ID: "bo", Name: "Bo"})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "gift", AccountID: "checking", Date: date(3, 2), Payee: "Aunt", CategoryID: "salary", Amount: usd(4321), MemberIDs: []string{"ann"}},
	)
	s := open(t, app, api, "/budgets?member=ann")
	s.WaitFor("Ann's money", has(s, "Ann and the household", "Come in for Ann so far", "$43.21", "The plan for all income"))
	for _, wrong := range []string{"Income you count on", "Not planned", "Over your income", "than comes in"} {
		if strings.Contains(s.Text(), wrong) {
			t.Errorf("the page of Ann says %q", wrong)
		}
	}
	if href, _ := s.Find("link", "The plan for all income").Attr("href"); href != "/budgets?month=2026-03" {
		t.Errorf("the whole plan is at %q", href)
	}
}
