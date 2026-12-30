// SPDX-License-Identifier: MIT

package apphost

import (
	"maps"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

func removePayment(t *testing.T, h *Host, id string) {
	t.Helper()
	if _, err := h.Transactions.Remove(t.Context(), []transactions.Ref{refTo(t, h, transfer.RowID(id, "in"))}); err != nil {
		t.Fatal(err)
	}
}

// owes makes the mortgage smaller.
func owes(t *testing.T, h *Host, amount int64) {
	t.Helper()
	if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "test.owes", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		account, err := kernel.Require(tx, kernel.Accounts, "home")
		if err != nil {
			return err
		}
		account.OpeningBalance.Amount = -amount
		return kernel.Put(tx, kernel.Accounts, account)
	}}); err != nil {
		t.Fatal(err)
	}
}

// Two halves of one day paid a due date. When one of them was removed, its taxes and insurance stayed.
func TestRemovingAHalfTakesItsTaxesAlsoWhenBothWereOfOneDay(t *testing.T) {
	for _, gone := range []string{"a", "b"} {
		now := utcOn(2026, 3, 10).Add(12 * time.Hour)
		h := mortgageWithTaxes(t, &now, 15)
		payPart(t, h, "a", utcOn(2026, 3, 10), 750_00)
		payPart(t, h, "b", utcOn(2026, 3, 10), 750_00)
		if got := taxesOf(t, h); len(got) != 1 {
			t.Fatalf("taxes and insurance on %v", got)
		}
		if removePayment(t, h, gone); len(taxesOf(t, h)) != 0 {
			t.Errorf("without %s there are still taxes and insurance on %v", gone, taxesOf(t, h))
		}
	}
}

// The payment of March paid the loan off by mistake, so nothing was owed in April and no interest was booked. When
// that payment was removed, the one of April still had none.
func TestInterestComesWhenSomethingIsOwedAfterAll(t *testing.T) {
	now := utcOn(2026, 4, 15).Add(12 * time.Hour)
	h := mortgageWithTaxes(t, &now, 15)
	owes(t, h, 5_000_00)
	payPart(t, h, "typo", utcOn(2026, 3, 15), 15_000_00)
	payPart(t, h, "apr", utcOn(2026, 4, 15), 1_500_00)
	if interest, _ := bookedShares(t, h); interest != 25_00 {
		t.Fatalf("%d of interest, want that of March", interest)
	}
	removePayment(t, h, "typo")
	if interest, _ := bookedShares(t, h); interest != 25_00 {
		t.Errorf("%d of interest, want that of April", interest)
	}
	payPart(t, h, "mar", utcOn(2026, 3, 15), 1_500_00)
	if interest, _ := bookedShares(t, h); interest != 25_00+18_63 {
		t.Errorf("%d of interest, want both", interest)
	}
}

// Somebody who says for the first time what is paid a month and what is in it says nothing about the months before.
// The next payment was booked with the taxes and insurance of April as well.
func TestTheFirstPaymentThatIsSavedSaysNothingAboutThePast(t *testing.T) {
	now := utcOn(2026, 3, 15).Add(12 * time.Hour)
	apr, yes := 6.0, true
	h, _, _ := openLoanApp(t, func() time.Time { return now }, []domain.Account{
		{ID: "checking", Name: "Checking", OwnerID: domain.GroupOwnerID, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(50_000_00, "USD")},
		{ID: "home", Name: "Mortgage", OwnerID: domain.GroupOwnerID, Class: domain.ClassLiability, Type: domain.TypeMortgage, Currency: "USD",
			OpeningBalance: money.New(-200_000_00, "USD"), InterestRateAPR: &apr, DueDayOfMonth: 15, IncludeInPayoff: &yes},
	}, nil, nil)
	payPart(t, h, "mar", utcOn(2026, 3, 15), 1_400_00)
	now = utcOn(2026, 4, 15).Add(12 * time.Hour)
	payPart(t, h, "apr", utcOn(2026, 4, 15), 1_400_00)
	now = utcOn(2026, 5, 2).Add(12 * time.Hour)
	form, err := h.Loans.Form(t.Context(), "home")
	if err != nil {
		t.Fatal(err)
	}
	payment, part := money.New(1_500_00, "USD"), money.New(200_00, "USD")
	form.Edit.Payment, form.Edit.Includes = &payment, &part
	if _, err := h.Loans.SetTerms(t.Context(), form.Edit); err != nil {
		t.Fatal(err)
	}
	now = utcOn(2026, 5, 10).Add(12 * time.Hour)
	payPart(t, h, "may", utcOn(2026, 5, 10), 1_600_00)
	if got, want := taxesOf(t, h), map[string]string{"2026-05": "05-10"}; !maps.Equal(got, want) {
		t.Errorf("taxes and insurance on %v, want %v", got, want)
	}
}
