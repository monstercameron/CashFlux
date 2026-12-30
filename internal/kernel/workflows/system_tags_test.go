// SPDX-License-Identifier: MIT

package workflows_test

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestWorkflowsFormHidesSystemTags(t *testing.T) {
	f, api := members(t)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"})
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "sys1", AccountID: "chk", Date: f.Today(), Payee: "Cafe", Amount: money.New(-10_00, "USD"), Tags: []string{domain.ReviewTag, domain.BalanceCheckpointTag, "coffee"}},
	)
	form, err := api.Form(t.Context(), workflows.Seed{})
	if err != nil {
		t.Fatal(err)
	}
	for _, sys := range domain.SystemTags() {
		if slices.Contains(form.Tags, sys) {
			t.Errorf("workflows Form offered system tag %q: %v", sys, form.Tags)
		}
	}
	if !slices.Contains(form.Tags, "coffee") {
		t.Errorf("workflows Form missing person tag coffee: %v", form.Tags)
	}
}
