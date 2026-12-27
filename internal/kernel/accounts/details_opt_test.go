// SPDX-License-Identifier: MIT

package accounts

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestDetailsOptParityAndPrealloc verifies that readDetailsBooks' preallocated own-transaction
// slice and shared debt/dues loading produce identical Details output to the full reference path.
func TestDetailsOptParityAndPrealloc(t *testing.T) {
	f := kerneltest.New(t)
	api := New(f.Kernel)
	now := f.Kernel.Now()
	apr := 18.5
	f.Store.Write(t, kernel.Accounts.Table(), "chk", domain.Account{
		ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD",
		OpeningBalance: money.New(5000_00, "USD"),
	})
	f.Store.Write(t, kernel.Accounts.Table(), "sav", domain.Account{
		ID: "sav", Name: "Savings", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "USD",
		OpeningBalance: money.New(2000_00, "USD"),
	})
	f.Store.Write(t, kernel.Accounts.Table(), "cc", domain.Account{
		ID: "cc", Name: "Card", Type: domain.TypeCreditCard, Class: domain.ClassLiability, Currency: "USD",
		OpeningBalance: money.New(-450_00, "USD"), InterestRateAPR: &apr, MinPayment: money.New(35_00, "USD"), DueDayOfMonth: 15,
	})
	f.Store.Write(t, kernel.Recurring.Table(), "rec-rent", domain.Recurring{
		ID: "rec-rent", Label: "Rent", AccountID: "chk", Amount: money.New(-1200_00, "USD"),
		Cadence: domain.CadenceMonthly, NextDue: now.AddDate(0, 0, 5),
	})
	for i := range 30 {
		acct := "chk"
		if i%3 == 1 {
			acct = "sav"
		} else if i%3 == 2 {
			acct = "cc"
		}
		f.Store.Write(t, kernel.Transactions.Table(), fmt.Sprintf("tx-%02d", i), domain.Transaction{
			ID: fmt.Sprintf("tx-%02d", i), AccountID: acct, Date: now.AddDate(0, 0, -i),
			Payee: "Merchant", Amount: money.New(-10_00, "USD"),
		})
	}

	got, err := api.Details(t.Context(), "chk", 30)
	if err != nil {
		t.Fatalf("Details: %v", err)
	}
	_, err = kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (struct{}, error) {
		account, err := kernel.Require(r, kernel.Accounts, "chk")
		if err != nil {
			return struct{}{}, err
		}
		fast, ownFast, err := readDetailsBooks(r, now, f.Kernel.Today(), account)
		if err != nil {
			return struct{}{}, err
		}
		if len(ownFast) != 10 || cap(ownFast) != 10 {
			t.Errorf("ownFast len=%d cap=%d, want exact preallocation 10/10", len(ownFast), cap(ownFast))
		}
		full, err := readBooks(r, now, f.Kernel.Today())
		if err != nil {
			return struct{}{}, err
		}
		want, err := full.details(account, ownFast, 30)
		if err != nil {
			return struct{}{}, err
		}
		if !reflect.DeepEqual(got.Past, want.Past) {
			t.Errorf("Past mismatch:\n got=%+v\nwant=%+v", got.Past, want.Past)
		}
		if !reflect.DeepEqual(got.Ahead, want.Ahead) {
			t.Errorf("Ahead mismatch:\n got=%+v\nwant=%+v", got.Ahead, want.Ahead)
		}
		if !reflect.DeepEqual(got.Soon, want.Soon) {
			t.Errorf("Soon mismatch:\n got=%+v\nwant=%+v", got.Soon, want.Soon)
		}
		if !reflect.DeepEqual(got.Low, want.Low) {
			t.Errorf("Low mismatch:\n got=%+v\nwant=%+v", got.Low, want.Low)
		}
		if fast.dues.Today != full.dues.Today || len(fast.dues.Items) != len(full.dues.Items) {
			t.Errorf("dues mismatch: fast=%d items (%v), full=%d items (%v)",
				len(fast.dues.Items), fast.dues.Today, len(full.dues.Items), full.dues.Today)
		}
		return struct{}{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = time.UTC
}
