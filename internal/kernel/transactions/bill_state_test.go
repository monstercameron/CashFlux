// SPDX-License-Identifier: MIT

package transactions_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// Regression tests for squad-1 L2, specialist-8 L-1, and specialist-8 L-3.
func TestDetailsBillPresenceAndBookedSource(t *testing.T) {
	ctx := t.Context()
	f := kerneltest.New(t)
	now := time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC)
	f.Clock.Set(now)

	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
	)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "gas", Name: "Gas", Kind: domain.KindExpense},
		domain.Category{ID: "subs", Name: "Subscriptions", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{
			ID: "tx-netflix", AccountID: "chk", CategoryID: "subs", Payee: "Netflix", Desc: "Netflix",
			Date: time.Date(2026, time.December, 11, 0, 0, 0, 0, time.UTC), Amount: money.New(-1799, "USD"),
			Source: domain.TxnSourceRecurring,
		},
		domain.Transaction{
			ID: "tx-chevron", AccountID: "chk", CategoryID: "gas", Payee: "Chevron", Desc: "Chevron",
			Date: time.Date(2026, time.December, 12, 0, 0, 0, 0, time.UTC), Amount: money.New(-5200, "USD"),
			Source: domain.TxnSourceManual,
		},
	)

	api := transactions.New(f.Kernel)
	deleteBill := func(id string) {
		t.Helper()
		if _, err := f.Do(ctx, kernel.Command{
			Name: "test.deleteBill", Needs: kernel.EditRecords,
			Plan: func(tx *kernel.Tx) error {
				_, err := kernel.Delete(tx, kernel.Recurring, id)
				return err
			},
		}); err != nil {
			t.Fatal(err)
		}
	}

	// L-1 & L-3: Netflix has SourceRecurring but no bill exists -> HasBill is false and Source is cleared.
	netflix, err := api.Transaction(ctx, "tx-netflix")
	if err != nil {
		t.Fatal(err)
	}
	if netflix.HasBill {
		t.Errorf("orphan recurring payment HasBill = true, want false")
	}
	if netflix.Source == transactions.SourceRecurring {
		t.Errorf("orphan recurring payment Source = %q, want empty", netflix.Source)
	}

	// L2: Chevron before bill -> HasBill false; after adding Chevron bill -> HasBill true; after deleting -> false.
	before, err := api.Transaction(ctx, "tx-chevron")
	if err != nil {
		t.Fatal(err)
	}
	if before.HasBill {
		t.Errorf("Chevron HasBill before bill = true, want false")
	}
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{
		ID: "rec-chevron", Label: "Chevron", Amount: money.New(-5200, "USD"),
		Cadence: domain.CadenceMonthly, NextDue: time.Date(2027, time.January, 12, 0, 0, 0, 0, time.UTC),
		AccountID: "chk", CategoryID: "gas",
	})
	afterAdd, err := api.Transaction(ctx, "tx-chevron")
	if err != nil {
		t.Fatal(err)
	}
	if !afterAdd.HasBill {
		t.Errorf("Chevron HasBill after creating bill = false, want true")
	}
	deleteBill("rec-chevron")
	afterDel, err := api.Transaction(ctx, "tx-chevron")
	if err != nil {
		t.Fatal(err)
	}
	if afterDel.HasBill {
		t.Errorf("Chevron HasBill after deleting bill = true, want false")
	}

	// Booked payment keeps SourceRecurring and LinkBill while bill exists, and drops both when deleted.
	due := time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC)
	bookedID := transfer.RowID(bills.BookingID("rec-gym", due), "transaction")
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{
		ID: "rec-gym", Label: "Gym", Amount: money.New(-5000, "USD"),
		Cadence: domain.CadenceMonthly, NextDue: due, AccountID: "chk", CategoryID: "subs",
	})
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
		ID: bookedID, AccountID: "chk", CategoryID: "subs", Desc: "Gym",
		Date: due, Amount: money.New(-5000, "USD"), Source: domain.TxnSourceRecurring,
	})
	paidRaw, err := bills.MarkPaid("", bills.RecurringBill("rec-gym"), due, now)
	if err != nil {
		t.Fatal(err)
	}
	f.Store.Write(t, "appkv", bills.PaidKey, paidRaw)

	booked, err := api.Transaction(ctx, bookedID)
	if err != nil {
		t.Fatal(err)
	}
	if !booked.HasBill || booked.Source != transactions.SourceRecurring {
		t.Fatalf("booked payment HasBill=%v Source=%q, want true and recurring", booked.HasBill, booked.Source)
	}
	deleteBill("rec-gym")
	bookedAfterDel, err := api.Transaction(ctx, bookedID)
	if err != nil {
		t.Fatal(err)
	}
	if bookedAfterDel.HasBill || bookedAfterDel.Source == transactions.SourceRecurring {
		t.Fatalf("booked payment after bill deleted: HasBill=%v Source=%q, want false and empty", bookedAfterDel.HasBill, bookedAfterDel.Source)
	}
}
