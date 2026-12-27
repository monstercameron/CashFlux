// SPDX-License-Identifier: MIT

package household_test

import (
	"fmt"
	"testing"

	"github.com/monstercameron/CashFlux/internal/accountview"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// Regression test for R7-specialist-9-6: PersonDetails counts personal and shared accounts/budgets
// separately so their sum equals the exact number of rows /accounts?member=<id> and /budgets?member=<id> open.
func TestPersonDetailsCountsMatchOpenedRows(t *testing.T) {
	h := open(t)
	var accts []domain.Account
	for i := range 4 {
		accts = append(accts, asset(fmt.Sprintf("marcus-%d", i), "ana", usd(100)))
	}
	for i := range 7 {
		a := asset(fmt.Sprintf("shared-%d", i), domain.GroupOwnerID, usd(100))
		a.Scope = domain.ScopeShared
		accts = append(accts, a)
	}
	archivedShared := asset("shared-old", domain.GroupOwnerID, usd(0))
	archivedShared.Scope, archivedShared.Archived = domain.ScopeShared, true
	accts = append(accts, archivedShared, asset("ben-only", "ben", usd(50)))
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, accts...)

	var buds []domain.Budget
	for i := range 2 {
		buds = append(buds, domain.Budget{
			ID: fmt.Sprintf("mb-%d", i), Name: fmt.Sprintf("Own %d", i),
			OwnerID: "ana", Scope: domain.ScopeIndividual, Period: domain.PeriodMonthly, Limit: usd(100),
		})
	}
	for i := range 8 {
		buds = append(buds, domain.Budget{
			ID: fmt.Sprintf("sb-%d", i), Name: fmt.Sprintf("Shared %d", i),
			OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(100),
		})
	}
	buds = append(buds, domain.Budget{
		ID: "ben-b", Name: "Ben only", OwnerID: "ben", Scope: domain.ScopeIndividual, Period: domain.PeriodMonthly, Limit: usd(100),
	})
	kerneltest.Seed(t, h.Fixture, kernel.Budgets, buds...)

	d, err := h.Open(t.Context(), "ana")
	if err != nil {
		t.Fatal(err)
	}
	p := d.Person
	if p.Accounts != 4 || p.SharedAccounts != 7 {
		t.Fatalf("Accounts=%d SharedAccounts=%d, want 4 and 7", p.Accounts, p.SharedAccounts)
	}
	if p.Budgets != 2 || p.SharedBudgets != 8 {
		t.Fatalf("Budgets=%d SharedBudgets=%d, want 2 and 8", p.Budgets, p.SharedBudgets)
	}

	// Verify exact parity with the filters used by Accounts and Budgets pages.
	openAccounts := 0
	for _, a := range accts {
		if !a.Archived && accountview.Visible(a.OwnerID, "ana") {
			openAccounts++
		}
	}
	if p.Accounts+p.SharedAccounts != openAccounts {
		t.Errorf("Accounts+SharedAccounts = %d, /accounts?member=ana opens %d", p.Accounts+p.SharedAccounts, openAccounts)
	}
	openBudgets := len(budgeting.ViewBudgets(buds, "ana"))
	if p.Budgets+p.SharedBudgets != openBudgets {
		t.Errorf("Budgets+SharedBudgets = %d, /budgets?member=ana opens %d", p.Budgets+p.SharedBudgets, openBudgets)
	}

	// A person with no personal accounts still sees the 7 shared accounts.
	cleo, err := h.Open(t.Context(), "cleo")
	if err != nil {
		t.Fatal(err)
	}
	if cleo.Person.Accounts != 0 || cleo.Person.SharedAccounts != 7 {
		t.Fatalf("cleo Accounts=%d SharedAccounts=%d, want 0 and 7", cleo.Person.Accounts, cleo.Person.SharedAccounts)
	}
}
