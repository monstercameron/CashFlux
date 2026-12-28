// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package dashboard_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// A household with very many records has the same page as others: every list is short, and says how
// much more there is.
func TestVeryManyRecords(t *testing.T) {
	h := household(t)
	const many = 60
	for i := range many {
		id := fmt.Sprintf("many-%02d", i)
		late := bill(123456789)
		late.ID, late.Label, late.NextDue = id, "Late bill "+id, on(3, 2)
		kerneltest.Seed(t, h.Fixture, kernel.Recurring, late)
		kerneltest.Seed(t, h.Fixture, kernel.Tasks, domain.Task{ID: id, Title: "Chore " + id, Status: domain.StatusOpen, Priority: domain.PriorityMedium, Due: on(3, 1)})
		kerneltest.Seed(t, h.Fixture, kernel.Transactions, domain.Transaction{ID: id, AccountID: "checking", Date: on(3, 17), Payee: "Shop " + id, Amount: usd(-100), CategoryID: "food"})
		kerneltest.Seed(t, h.Fixture, kernel.Categories, domain.Category{ID: id, Name: "Category " + id, Kind: domain.KindExpense})
		kerneltest.Seed(t, h.Fixture, kernel.Budgets, domain.Budget{ID: id, Name: "Budget " + id, CategoryID: id, Period: domain.PeriodMonthly, Limit: usd(100)})
	}
	s := h.open(t, "/")
	s.WaitFor("the late bills", has(s, "Show 57 more late payments"))
	s.WaitFor("the budgets", has(s, "All 61 budgets"))
	s.WaitFor("the to-dos", has(s, "61 late"))
	text := s.Text()
	for _, list := range []struct {
		of   string
		most int
	}{{"Chore many-", 8}, {"Shop many-", 5}, {"Budget many-", 5}} {
		if shown := strings.Count(text, list.of); shown > list.most {
			t.Errorf("%d of %q are on the page", shown, list.of)
		}
	}
	s = h.open(t, "/?open=look")
	s.WaitFor("the shortened lists", has(s, "more things to look at"))
	if shown := len(s.QueryAll(`[role="dialog"] li`)); shown > 24 {
		t.Errorf("%d rows are open in the drawer", shown)
	}
}
