// SPDX-License-Identifier: MIT

package apphost

import (
	"io"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

func TestAccountEditChecksEscrowAndClearsOldKindFields(t *testing.T) {
	now := time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	apr := 6.0
	esc := money.New(300_00, "USD")
	include := true

	setup := func(t *testing.T, accts []domain.Account) *Host {
		t.Helper()
		app, err := appstate.New(io.Discard, false)
		if err != nil {
			t.Fatal(err)
		}
		app.SetClock(func() time.Time { return now })
		if err := app.Store().Load(store.Dataset{
			Settings: store.Settings{BaseCurrency: "USD"},
			Accounts: accts,
		}); err != nil {
			t.Fatal(err)
		}
		h, err := New(app, Options{})
		if err != nil {
			t.Fatal(err)
		}
		return h
	}

	t.Run("refuses_min_payment_at_or_below_payment_includes", func(t *testing.T) {
		h := setup(t, []domain.Account{
			{ID: "home", Name: "Mortgage", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassLiability, Type: domain.TypeMortgage, Currency: "USD",
				OpeningBalance: money.New(-100_000_00, "USD"), InterestRateAPR: &apr, MinPayment: money.New(1_500_00, "USD"), PaymentIncludes: &esc, DueDayOfMonth: 15},
		})
		f, err := h.Accounts.Form(t.Context(), "home")
		if err != nil {
			t.Fatal(err)
		}
		for _, bad := range []money.Money{money.New(200_00, "USD"), money.New(300_00, "USD"), money.Zero("USD")} {
			edit := f.Edit
			edit.MinPayment = bad
			if _, err := h.Accounts.Edit(t.Context(), edit); err == nil {
				t.Errorf("Accounts.Edit accepted MinPayment=%v with PaymentIncludes=$300", bad)
			}
		}
	})

	t.Run("converting_mortgage_to_checking_clears_loan_fields", func(t *testing.T) {
		h := setup(t, []domain.Account{
			{ID: "home", Name: "Old Mortgage", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassLiability, Type: domain.TypeMortgage, Currency: "USD",
				OpeningBalance: money.New(0, "USD"), InterestRateAPR: &apr, MinPayment: money.New(1_500_00, "USD"),
				PaymentIncludes: &esc, TermMonths: 360, OriginationDate: time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC),
				DueDayOfMonth: 15, IncludeInPayoff: &include},
		})
		f, err := h.Accounts.Form(t.Context(), "home")
		if err != nil {
			t.Fatal(err)
		}
		f.Edit.Type = domain.TypeChecking
		if _, err := h.Accounts.Edit(t.Context(), f.Edit); err != nil {
			t.Fatal(err)
		}
		acc, err := kernel.Query(t.Context(), h.Kernel, func(r kernel.Reader) (domain.Account, error) {
			return kernel.Require(r, kernel.Accounts, "home")
		})
		if err != nil {
			t.Fatal(err)
		}
		if acc.PaymentIncludes != nil || acc.TermMonths != 0 || !acc.OriginationDate.IsZero() || acc.IncludeInPayoff != nil || acc.LiabilitySign != "" {
			t.Errorf("Checking kept stale loan fields: %+v", acc)
		}
	})

	t.Run("converting_mortgage_to_card_clears_installment_fields_and_savings_to_card_clears_monthly_savings", func(t *testing.T) {
		h := setup(t, []domain.Account{
			{ID: "home", Name: "Old Mortgage", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassLiability, Type: domain.TypeMortgage, Currency: "USD",
				OpeningBalance: money.New(0, "USD"), InterestRateAPR: &apr, MinPayment: money.New(1_500_00, "USD"),
				PaymentIncludes: &esc, TermMonths: 360, OriginationDate: time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC),
				DueDayOfMonth: 15, IncludeInPayoff: &include},
			{ID: "sav", Name: "Savings", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD",
				OpeningBalance: money.New(0, "USD"), MonthlySavings: money.New(500_00, "USD"), LockUntil: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)},
		})
		fh, err := h.Accounts.Form(t.Context(), "home")
		if err != nil {
			t.Fatal(err)
		}
		fh.Edit.Type = domain.TypeCreditCard
		if _, err := h.Accounts.Edit(t.Context(), fh.Edit); err != nil {
			t.Fatal(err)
		}
		card, err := kernel.Query(t.Context(), h.Kernel, func(r kernel.Reader) (domain.Account, error) {
			return kernel.Require(r, kernel.Accounts, "home")
		})
		if err != nil {
			t.Fatal(err)
		}
		if card.PaymentIncludes != nil || card.TermMonths != 0 || !card.OriginationDate.IsZero() {
			t.Errorf("Card kept installment fields: %+v", card)
		}

		fs, err := h.Accounts.Form(t.Context(), "sav")
		if err != nil {
			t.Fatal(err)
		}
		fs.Edit.Type = domain.TypeCreditCard
		if _, err := h.Accounts.Edit(t.Context(), fs.Edit); err != nil {
			t.Fatal(err)
		}
		converted, err := kernel.Query(t.Context(), h.Kernel, func(r kernel.Reader) (domain.Account, error) {
			return kernel.Require(r, kernel.Accounts, "sav")
		})
		if err != nil {
			t.Fatal(err)
		}
		if !converted.MonthlySavings.IsZero() || !converted.LockUntil.IsZero() {
			t.Errorf("Card converted from Savings kept asset fields: MonthlySavings=%v LockUntil=%v", converted.MonthlySavings, converted.LockUntil)
		}
	})
}
