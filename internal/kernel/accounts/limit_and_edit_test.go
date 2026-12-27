// SPDX-License-Identifier: MIT

package accounts_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestDetailsLimitUsedUsesCarduseAndRemoveClearsGoalDebtStart(t *testing.T) {
	f := kerneltest.New(t)
	now := time.Date(2026, time.March, 15, 12, 0, 0, 0, time.UTC)
	f.Clock.Set(now)
	apr := 6.0
	esc := money.New(300_00, "USD")
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "card", Name: "Visa", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD",
			OpeningBalance: money.New(-1_000_01, "USD"), CreditLimit: money.New(1_000_00, "USD")},
		domain.Account{ID: "home", Name: "Mortgage", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassLiability, Type: domain.TypeMortgage, Currency: "USD",
			OpeningBalance: money.New(-100_000_00, "USD"), InterestRateAPR: &apr, MinPayment: money.New(1_500_00, "USD"), PaymentIncludes: &esc, DueDayOfMonth: 15},
	)
	kerneltest.Seed(t, f, kernel.Goals,
		domain.Goal{ID: "g-card", Name: "Pay off Visa", AccountID: "card", TargetAmount: money.New(1_000_00, "USD"),
			DebtStart: &domain.GoalDebtStart{At: now}},
	)
	svc := accounts.New(f.Kernel)
	det, err := svc.Details(t.Context(), "card", 30)
	if err != nil {
		t.Fatal(err)
	}
	if det.LimitUsed == nil || *det.LimitUsed != 101 {
		t.Fatalf("over-limit LimitUsed=%v, want 101", det.LimitUsed)
	}
	form, err := svc.Form(t.Context(), "home")
	if err != nil {
		t.Fatal(err)
	}
	form.Edit.MinPayment = money.New(200_00, "USD")
	if _, err := svc.Edit(t.Context(), form.Edit); err == nil {
		t.Fatal("expected Accounts.Edit to refuse MinPayment <= PaymentIncludes")
	}
	if _, err := svc.Remove(t.Context(), "card"); err != nil {
		t.Fatal(err)
	}
	g, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (domain.Goal, error) {
		return kernel.Require(r, kernel.Goals, "g-card")
	})
	if err != nil {
		t.Fatal(err)
	}
	if g.AccountID != "" || g.DebtStart != nil {
		t.Errorf("Remove did not clear goal AccountID/DebtStart: %+v", g)
	}
}
