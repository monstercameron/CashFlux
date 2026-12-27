// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
)

// Somebody splits the interest that the app booked. When the app works the entry out anew, the split stays and its
// lines share the new amount in the same proportions. Undo brings back the lines as they were.
func TestASplitOfBookedInterestFollowsItsAmount(t *testing.T) {
	now := time.Date(2026, 3, 16, 12, 0, 0, 0, time.UTC)
	h := smallCar(t, &now, 20_000_00, 0, nil)
	if _, err := h.Accounts.Transfer(t.Context(), accounts.Transfer{ID: "p", FromAccountID: "checking", ToAccountID: "car", Amount: money.New(500_00, "USD"), Day: utcOn(2026, 3, 15)}); err != nil {
		t.Fatal(err)
	}
	id := repay.ShareID(repay.InterestPrefix, "car", utcOn(2026, 3, 15))
	entry := func() domain.Transaction {
		t.Helper()
		out, err := kernel.Query(t.Context(), h.Kernel, func(r kernel.Reader) (domain.Transaction, error) { return kernel.Require(r, kernel.Transactions, id) })
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "test.split", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		interest, err := kernel.Require(tx, kernel.Transactions, id)
		if err != nil {
			return err
		}
		interest.SetSplits([]domain.CategorySplit{{MemberID: "a", Amount: money.New(-25_00, "USD")}, {MemberID: "b", Amount: money.New(-75_00, "USD")}})
		return kernel.Put(tx, kernel.Transactions, interest)
	}}); err != nil {
		t.Fatal(err)
	}
	check := func(when string, whole, first, second int64) {
		t.Helper()
		got := entry()
		if len(got.Splits) != 2 || got.Amount.Amount != whole || got.Splits[0].Amount.Amount != first || got.Splits[1].Amount.Amount != second {
			t.Errorf("%s: %v split into %+v; want %d = %d + %d", when, got.Amount, got.Splits, whole, first, second)
		}
	}
	check("booked", -100_00, -25_00, -75_00)
	form, err := h.Loans.Form(t.Context(), "car")
	if err != nil {
		t.Fatal(err)
	}
	rate, err := money.Percent(7.777)
	if err != nil {
		t.Fatal(err)
	}
	edit := form.Edit
	edit.Rate, edit.RateKind = &rate, loans.RateWasWrong
	receipt, err := h.Loans.SetTerms(t.Context(), edit)
	if err != nil {
		t.Fatal(err)
	}
	check("another rate", -129_62, -32_41, -97_21)
	if _, err := h.Kernel.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	check("undone", -100_00, -25_00, -75_00)
}
