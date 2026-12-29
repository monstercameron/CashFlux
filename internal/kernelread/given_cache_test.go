// SPDX-License-Identifier: MIT

package kernelread_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestDebtGivenCacheStaysFresh verifies that kernelread.given is computed once across repeated
// queries and invalidated after adding, editing, deleting, and undoing a debt payment.
func TestDebtGivenCacheStaysFresh(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Accounts, card("visa", 500_00),
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(1000_00, "USD")},
		domain.Account{ID: "sav", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD"})
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "bill", Label: "Visa", Amount: money.New(-50_00, "USD"), Cadence: domain.CadenceMonthly,
		NextDue: f.Now().AddDate(0, 1, 0), AccountID: "chk", PaysAccountID: "visa"})

	makePair := func(group string, date time.Time, cents int64) (out, in domain.Transaction) {
		out = domain.Transaction{ID: group + "-out", AccountID: "chk", TransferAccountID: "visa", TransferGroupID: group, Payee: "Visa", Date: date, Amount: money.New(-cents, "USD")}
		in = out
		in.ID, in.AccountID, in.TransferAccountID, in.Amount = group+"-in", "visa", "chk", money.New(cents, "USD")
		return out, in
	}

	mustDo := func(name string, plan func(*kernel.Tx) error) kernel.Receipt {
		t.Helper()
		rc, err := f.Kernel.Do(t.Context(), kernel.Command{Name: name, Needs: kernel.EditRecords, Plan: plan})
		if err != nil {
			t.Fatal(err)
		}
		return rc
	}

	ask := func() (count, worked int) {
		t.Helper()
		for range 3 {
			set, calls, err := kernel.CheckCachedDeps(t.Context(), f.Kernel, func(r kernel.Reader) (kernelread.BillPaymentSet, error) {
				return kernelread.BillPayments(r, "bill", kernelread.BillPaymentBooks{Today: f.Today(), Now: f.Now()})
			})
			if err != nil {
				t.Fatal(err)
			}
			count = set.Count
			for _, call := range calls {
				if call.Name == "kernelread.given" && !call.Hit {
					worked++
				}
			}
		}
		return count, worked
	}

	if count, worked := ask(); count != 0 || worked != 1 {
		t.Errorf("initial: %d payments, worked out %d times, want 0 and 1", count, worked)
	}

	// Add payment.
	out, in := makePair("one", f.Today().AddDate(0, 0, -3), 50_00)
	mustDo("test.add", func(tx *kernel.Tx) error {
		if err := kernel.Put(tx, kernel.Transactions, out); err != nil {
			return err
		}
		return kernel.Put(tx, kernel.Transactions, in)
	})
	if count, worked := ask(); count != 1 || worked != 1 {
		t.Errorf("after add: %d payments, worked out %d times, want 1 and 1", count, worked)
	}

	// Edit payment to go to savings instead of the card, then undo the edit.
	editReceipt := mustDo("test.edit", func(tx *kernel.Tx) error {
		out2, in2 := out, in
		out2.TransferAccountID, in2.AccountID = "sav", "sav"
		if err := kernel.Put(tx, kernel.Transactions, out2); err != nil {
			return err
		}
		return kernel.Put(tx, kernel.Transactions, in2)
	})
	if count, worked := ask(); count != 0 || worked != 1 {
		t.Errorf("after edit away from debt: %d payments, worked out %d times, want 0 and 1", count, worked)
	}
	if _, err := f.Kernel.Undo(t.Context(), editReceipt); err != nil {
		t.Fatal(err)
	}
	if count, worked := ask(); count != 1 || worked != 1 {
		t.Errorf("after undo edit: %d payments, worked out %d times, want 1 and 1", count, worked)
	}

	// Delete payment.
	delReceipt := mustDo("test.delete", func(tx *kernel.Tx) error {
		if _, err := kernel.Delete(tx, kernel.Transactions, out.ID); err != nil {
			return err
		}
		_, err := kernel.Delete(tx, kernel.Transactions, in.ID)
		return err
	})
	if count, worked := ask(); count != 0 || worked != 1 {
		t.Errorf("after delete: %d payments, worked out %d times, want 0 and 1", count, worked)
	}

	// Undo delete.
	if _, err := f.Kernel.Undo(t.Context(), delReceipt); err != nil {
		t.Fatal(err)
	}
	if count, worked := ask(); count != 1 || worked != 1 {
		t.Errorf("after undo delete: %d payments, worked out %d times, want 1 and 1", count, worked)
	}
}
