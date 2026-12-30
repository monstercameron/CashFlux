// SPDX-License-Identifier: MIT

package credit_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/credit"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestCreditPageMemberNoneShowsOnlySharedCards(t *testing.T) {
	f := kerneltest.New(t)
	f.Clock.Set(time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC))
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "m1", Name: "Alice"})
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "shared-card", Name: "Shared Visa", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD",
			OpeningBalance: money.New(-500_00, "USD"), CreditLimit: money.New(2_000_00, "USD")},
		domain.Account{ID: "alice-card", Name: "Alice Card", OwnerID: "m1", Scope: domain.ScopeIndividual, Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD",
			OpeningBalance: money.New(-300_00, "USD"), CreditLimit: money.New(1_000_00, "USD")},
	)
	svc := credit.New(f.Kernel)
	page, err := svc.Page(t.Context(), credit.View{MemberID: "none"})
	if err != nil {
		t.Fatalf("Credit.Page(MemberID=\"none\") returned error: %v", err)
	}
	if len(page.Cards) != 1 || page.Cards[0].AccountID != "shared-card" {
		t.Errorf("got cards %+v, want only shared-card", page.Cards)
	}
	if page.Answer.Owed.Amount.Amount != 500_00 {
		t.Errorf("Owed=%v, want $500.00", page.Answer.Owed.Amount)
	}
	// Unknown member IDs still return ErrNotFound.
	if _, err := svc.Page(t.Context(), credit.View{MemberID: "nobody"}); err == nil {
		t.Errorf("expected error for unknown member ID")
	}
}
