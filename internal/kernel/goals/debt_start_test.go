// SPDX-License-Identifier: MIT

package goals_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestDebtGoalStartAndUnratedSentinel(t *testing.T) {
	f := kerneltest.New(t)
	now := time.Date(2026, time.March, 15, 12, 0, 0, 0, time.UTC)
	f.Clock.Set(now)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(5_000_00, "USD")},
		domain.Account{ID: "visa", Name: "Visa", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", LiabilitySign: domain.LiabilityNegativeOwed, OpeningBalance: money.New(100_00, "USD")},
		domain.Account{ID: "chf-loan", Name: "Swiss Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "CHF", OpeningBalance: money.New(-5_000_00, "CHF")},
	)
	kerneltest.Seed(t, f, kernel.Goals,
		domain.Goal{ID: "g-chf", Name: "Pay off Swiss Loan", AccountID: "chf-loan", TargetAmount: money.New(5_000_00, "USD"), CreatedAt: time.Date(2026, time.March, 1, 0, 0, 0, 0, time.UTC)},
		domain.Goal{ID: "g-ask", Name: "Pay down Visa", TargetAmount: money.New(1_000_00, "USD"), CurrentAmount: money.Zero("USD"), CreatedAt: time.Date(2026, time.March, 1, 0, 0, 0, 0, time.UTC)},
	)
	svc := goals.New(f.Kernel)

	// A yes remembers when the goal began, and a no forgets it.
	if _, err := svc.AnswerDebt(t.Context(), "g-ask", "visa", true); err != nil {
		t.Fatal(err)
	}
	stored, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (domain.Goal, error) {
		return kernel.Require(r, kernel.Goals, "g-ask")
	})
	if err != nil {
		t.Fatal(err)
	}
	if stored.DebtStart == nil || !stored.DebtStart.At.Equal(f.Kernel.Today()) {
		t.Fatalf("a yes remembered %+v", stored.DebtStart)
	}
	if _, err := svc.AnswerDebt(t.Context(), "g-ask", "visa", false); err != nil {
		t.Fatal(err)
	}
	stored, err = kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (domain.Goal, error) {
		return kernel.Require(r, kernel.Goals, "g-ask")
	})
	if err != nil {
		t.Fatal(err)
	}
	if stored.DebtStart != nil || stored.AccountID != "" {
		t.Fatalf("expected AnswerDebt(false) to clear DebtStart and AccountID, got %+v", stored)
	}

	// Unlinking and finishing an unrated CHF debt goal never stores the 1 CHF sentinel.
	g, err := svc.Goal(t.Context(), "g-chf")
	if err != nil {
		t.Fatal(err)
	}
	draft := g.Form.Draft
	draft.AccountID = ""
	draft.Day = time.Date(2026, time.August, 1, 0, 0, 0, 0, time.UTC)
	if _, err := svc.Outcome(t.Context(), goals.OutcomeAsk{Draft: &draft}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Edit(t.Context(), goals.Edit{Draft: draft, Stamp: g.Form.Stamp}); err != nil {
		t.Fatal(err)
	}
	chfStored, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (domain.Goal, error) {
		return kernel.Require(r, kernel.Goals, "g-chf")
	})
	if err != nil {
		t.Fatal(err)
	}
	if chfStored.CurrentAmount != money.Zero("USD") {
		t.Errorf("unlink stored %v, want 0 USD", chfStored.CurrentAmount)
	}
	if _, err := svc.Finish(t.Context(), "g-chf"); err != nil {
		t.Fatal(err)
	}
}
