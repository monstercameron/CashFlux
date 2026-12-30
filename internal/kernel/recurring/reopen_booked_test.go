// SPDX-License-Identifier: MIT

package recurring

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
)

func TestDeletingBookedPaymentReopensDueDateAndUndoIsExact(t *testing.T) {
	rent := bill("rent", day(2, 28))
	rent.Cadence, rent.SmoothIntoBudgets, rent.FirstDue, rent.CreatedAt = domain.CadenceYearly, true, day(2, 28), day(1, 2)
	rent.Amount = usd(-600_00)
	f, api := setup(t, rent)
	f.Clock.Set(day(2, 28).Add(12 * time.Hour))
	if paid, err := api.Pay(t.Context(), Payment{ID: "rent", Due: day(2, 28), Amount: usd(600_00)}); err != nil || paid.Already {
		t.Fatalf("first Pay: %+v, %v", paid, err)
	}
	if next := item(t, f, "rent").NextDue; !next.Equal(day(2, 28).AddDate(1, 0, 0)) {
		t.Fatalf("expected nextDue advanced to 2027-02-28, got %s", next)
	}
	// Delete more than 45 days later to prove booked payments are not blocked by matchBefore.
	f.Clock.Set(day(5, 10).Add(12 * time.Hour))
	beforeDelete := f.Store.Dump()
	row := booked(t, f)[0]
	deleted, err := f.Do(t.Context(), kernel.Command{Name: "test.delete", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		_, err := kernel.Delete(tx, kernel.Transactions, row.ID)
		return err
	}})
	if err != nil {
		t.Fatal(err)
	}
	if next := item(t, f, "rent").NextDue; !next.Equal(day(2, 28)) {
		t.Fatalf("after deleting booked payment, nextDue = %s, want %s", next, day(2, 28))
	}
	isSettled, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (bool, error) {
		d, err := kernelread.ReadDueDates(r)
		if err != nil {
			return false, err
		}
		return d.Settled("recurring:rent", day(2, 28))
	})
	if err != nil || isSettled {
		t.Fatalf("after deletion settled=%v err=%v, want false", isSettled, err)
	}
	// Undo and Redo restore exact bytes.
	undone, err := f.Undo(t.Context(), deleted)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(beforeDelete, f.Store.Dump()) {
		t.Fatal("Undo of deleting a booked payment did not restore exact bytes")
	}
	if _, err := f.Undo(t.Context(), undone); err != nil {
		t.Fatal(err)
	}
	// Paying again succeeds with the new amount.
	if paid, err := api.Pay(t.Context(), Payment{ID: "rent", Due: day(2, 28), Amount: usd(620_00)}); err != nil || paid.Already {
		t.Fatalf("re-Pay after deletion: %+v, %v", paid, err)
	}
	if rows := booked(t, f); len(rows) != 1 || rows[0].Amount != usd(-620_00) {
		t.Fatalf("after re-Pay booked rows = %+v", rows)
	}
}

func TestDeletingBookedTransferPaymentReopensDueDate(t *testing.T) {
	car := carBill(func(b *domain.Recurring) {
		b.Cadence, b.PaysAccountID, b.CategoryID, b.SmoothIntoBudgets = domain.CadenceQuarterly, "car", "fun", true
		b.CreatedAt, b.FirstDue = day(1, 2), day(3, 17)
	})
	f, api := setup(t, car)
	f.Clock.Set(day(3, 17).Add(12 * time.Hour))
	if paid, err := api.Pay(t.Context(), Payment{ID: "car-bill", Due: day(3, 17)}); err != nil || paid.Already {
		t.Fatalf("Pay: %+v, %v", paid, err)
	}
	f.Clock.Set(day(3, 20).Add(12 * time.Hour))
	rows := booked(t, f)
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.delete", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		for _, r := range rows {
			if _, err := kernel.Delete(tx, kernel.Transactions, r.ID); err != nil {
				return err
			}
		}
		return nil
	}}); err != nil {
		t.Fatal(err)
	}
	if next := item(t, f, "car-bill").NextDue; !next.Equal(day(3, 17)) {
		t.Fatalf("nextDue = %s, want %s", next, day(3, 17))
	}
	if paid, err := api.Pay(t.Context(), Payment{ID: "car-bill", Due: day(3, 17)}); err != nil || paid.Already {
		t.Fatalf("re-Pay transfer: %+v, %v", paid, err)
	}
}

func TestDeletingBookedPaymentOnCancelledBillLetsGoInHistory(t *testing.T) {
	for _, sameDay := range []bool{false, true} {
		name := "later day"
		if sameDay {
			name = "same day"
		}
		t.Run(name, func(t *testing.T) {
			ins := bill("ins", day(2, 28))
			ins.Label, ins.Amount, ins.Cadence = "Insurance", usd(-600_00), domain.CadenceYearly
			ins.SmoothIntoBudgets, ins.FirstDue, ins.CreatedAt = true, day(2, 28), day(1, 2)
			f, api := setup(t, ins)
			f.Clock.Set(day(2, 28).Add(12 * time.Hour))
			if _, err := api.Pay(t.Context(), Payment{ID: "ins", Due: day(2, 28), Amount: usd(600_00)}); err != nil {
				t.Fatal(err)
			}
			f.Clock.Set(day(3, 3).Add(12 * time.Hour))
			if _, err := api.Cancel(t.Context(), "Insurance"); err != nil {
				t.Fatal(err)
			}
			if !sameDay {
				f.Clock.Set(day(3, 5).Add(12 * time.Hour))
			}
			row := booked(t, f)[0]
			if _, err := f.Do(t.Context(), kernel.Command{Name: "test.delete", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				_, err := kernel.Delete(tx, kernel.Transactions, row.ID)
				return err
			}}); err != nil {
				t.Fatal(err)
			}
			got := item(t, f, "ins")
			if _, owned := domain.BillVersions(got.History).OwnerOf(day(2, 28)); owned {
				t.Fatalf("due date 2026-02-28 still owned in history after deleting payment on cancelled bill: %+v", got.History)
			}
			if !slices.ContainsFunc(got.History[len(got.History)-1].LetGo, day(2, 28).Equal) {
				t.Fatalf("expected 2026-02-28 in LetGo, got %+v", got.History)
			}
		})
	}
}
