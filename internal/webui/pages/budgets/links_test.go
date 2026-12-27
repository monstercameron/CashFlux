// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package budgets_test

import (
	"fmt"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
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
