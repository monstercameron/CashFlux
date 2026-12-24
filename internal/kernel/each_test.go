// SPDX-License-Identifier: MIT

package kernel_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestEachProtectsCacheAndSeesStagedChanges(t *testing.T) {
	f := kerneltest.New(t)
	acct := domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD"}
	tx1 := domain.Transaction{
		ID: "t1", AccountID: "chk", Date: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC),
		Payee: "Coffee", Desc: "Latte", Amount: money.New(-500, "USD"), Tags: []string{"daily"},
	}
	tx2 := domain.Transaction{
		ID: "t2", AccountID: "chk", Date: time.Date(2026, 6, 2, 0, 0, 0, 0, time.UTC),
		Payee: "Market", Desc: "Groceries", Amount: money.New(-4200, "USD"),
	}
	kerneltest.Seed(t, f, kernel.Accounts, acct)
	kerneltest.Seed(t, f, kernel.Transactions, tx1, tx2)

	// 1. Overwriting scalar fields or reassigning slice headers on the value passed to Each
	// cannot mutate the cached record because Each passes each element by value.
	var ids []string
	_, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (struct{}, error) {
		return struct{}{}, kernel.Each(r, kernel.Transactions, func(tx domain.Transaction) error {
			ids = append(ids, tx.ID)
			tx.Payee = "MUTATED"
			tx.Tags = []string{"replaced"}
			return nil
		})
	})
	if err != nil {
		t.Fatalf("Each scalar mutation test: %v", err)
	}
	if got := strings.Join(ids, ","); got != "t1,t2" {
		t.Fatalf("ids = %q, want t1,t2", got)
	}
	after, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) ([]domain.Transaction, error) {
		return kernel.List(r, kernel.Transactions)
	})
	if err != nil {
		t.Fatal(err)
	}
	if after[0].Payee != "Coffee" || len(after[0].Tags) != 1 || after[0].Tags[0] != "daily" {
		t.Fatalf("cache mutated by Each callback: %+v", after[0])
	}

	// 2. With VerifyReads enabled (as in kerneltest), mutating a shared slice element
	// inside Each is detected and fails with ErrInternal, matching kernel.List.
	_, err = kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (struct{}, error) {
		return struct{}{}, kernel.Each(r, kernel.Transactions, func(tx domain.Transaction) error {
			if tx.ID == "t1" {
				tx.Tags[0] = "corrupted"
			}
			return nil
		})
	})
	if !errors.Is(err, kernel.ErrInternal) {
		t.Fatalf("VerifyReads did not catch reference mutation in Each: got %v, want ErrInternal", err)
	}
	// Restore clean record for the staged test below.
	kerneltest.Seed(t, f, kernel.Transactions, tx1, tx2)

	// 3. Inside kernel.Do, Each observes staged creates/updates/deletes in id order.
	var seen []string
	_, err = f.Kernel.Do(t.Context(), kernel.Command{
		Name:  "test.each-staged",
		Needs: kernel.EditRecords,
		Plan: func(tx *kernel.Tx) error {
			if _, err := kernel.Delete(tx, kernel.Transactions, "t2"); err != nil {
				return err
			}
			tx3 := tx1
			tx3.ID = "t3"
			if err := kernel.Create(tx, kernel.Transactions, tx3); err != nil {
				return err
			}
			return kernel.Each(tx, kernel.Transactions, func(v domain.Transaction) error {
				seen = append(seen, v.ID)
				return nil
			})
		},
	})
	if err != nil {
		t.Fatalf("Each inside Do: %v", err)
	}
	if got := strings.Join(seen, ","); got != "t1,t3" {
		t.Fatalf("staged ids = %q, want t1,t3", got)
	}
}
