// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/money"
)

// savedBill is the bill of carHousehold as it is saved.
func savedBill(t *testing.T, h *Host, id string) domain.Recurring {
	t.Helper()
	got, err := kernel.Query(t.Context(), h.Kernel, func(r kernel.Reader) (domain.Recurring, error) {
		return kernel.Require(r, kernel.Recurring, id)
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func transactionsOf(t *testing.T, h *Host) []domain.Transaction {
	t.Helper()
	rows, err := kernel.Query(t.Context(), h.Kernel, func(r kernel.Reader) ([]domain.Transaction, error) {
		return kernel.List(r, kernel.Transactions)
	})
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

// sendToCar transfers dollars from the checking account to the car loan today.
func sendToCar(t *testing.T, h *Host, id string, now time.Time, amount int64) {
	t.Helper()
	if _, err := h.Accounts.Transfer(t.Context(), accounts.Transfer{ID: id, FromAccountID: "checking", ToAccountID: "car",
		Amount: money.New(amount, "USD"), Day: now}); err != nil {
		t.Fatal(err)
	}
}

// Paying what is left of a bill of $620.00 had made it a bill of $420.00 for good.
func TestPayingTheRestOfABillKeepsItsAmount(t *testing.T) {
	now := utcOn(2026, 3, 10).Add(12 * time.Hour)
	h := carHousehold(t, &now, 620_00, 12, 620_00)
	sendToCar(t, h, "part", now, 200_00)
	paid, err := h.Recurring.Pay(t.Context(), recurring.Payment{ID: "bill", Due: utcOn(2026, 3, 12)})
	if err != nil {
		t.Fatal(err)
	}
	got := savedBill(t, h, "bill")
	if got.Amount != money.New(-620_00, "USD") || !got.NextDue.Equal(utcOn(2026, 4, 12)) || got.PaysAccountID != "car" {
		t.Errorf("the bill is %v, next on %v, and pays %q", got.Amount, got.NextDue, got.PaysAccountID)
	}
	sent := int64(0)
	for _, row := range transactionsOf(t, h) {
		if row.AccountID == "checking" && row.Source == domain.TxnSourceRecurring {
			sent += row.Amount.Amount
		}
	}
	if sent != -420_00 {
		t.Errorf("%d cents were paid, want the 420.00 that were left", sent)
	}
	if _, err := h.Kernel.Undo(t.Context(), paid.Receipt); err != nil {
		t.Fatal(err)
	}
	if got := savedBill(t, h, "bill"); got.Amount != money.New(-620_00, "USD") || !got.NextDue.Equal(utcOn(2026, 3, 12)) {
		t.Errorf("after Undo the bill is %v, next on %v", got.Amount, got.NextDue)
	}
}
