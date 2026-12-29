// SPDX-License-Identifier: MIT

package recurring

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func setLeftOut(t *testing.T, f *kerneltest.Fixture, id string, leftOut bool) kernel.Receipt {
	t.Helper()
	rec, err := f.Do(t.Context(), kernel.Command{Name: "test.setLeftOut", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		txn, ok, err := kernel.Get(tx, kernel.Transactions, id)
		if err != nil {
			return err
		}
		if !ok {
			t.Fatalf("transaction %q not found", id)
		}
		txn.ExcludeFromReports = leftOut
		return kernel.Put(tx, kernel.Transactions, txn)
	}})
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

// TestLeavingOutMatchedPaymentOnOpenSpreadBillReopensAndMatchesReal verifies F1:
// marking an already-matched manual payment ExcludeFromReports=true detaches its TxnLinkBillMatch,
// lets the real payment match (instead of double-counting $600), and Undo/Redo restore exact bytes.
func TestLeavingOutMatchedPaymentOnOpenSpreadBillReopensAndMatchesReal(t *testing.T) {
	t.Run("real added after ExcludeFromReports", func(t *testing.T) {
		ins := bill("ins", day(3, 28))
		ins.Label, ins.Amount, ins.Cadence = "Insurance", usd(-600_00), domain.CadenceYearly
		ins.SmoothIntoBudgets, ins.FirstDue, ins.CreatedAt = true, day(3, 28), day(1, 2)
		f, _ := setup(t, ins)

		f.Clock.Set(day(3, 28).Add(12 * time.Hour))
		arrive(t, f, "dup", day(3, 28), "Insurance", -600_00)
		if got := links(t, f); got["ins|2026-03-28"] != "dup" {
			t.Fatalf("expected dup matched to ins|2026-03-28, got %+v", got)
		}

		beforeExclude := f.Store.Dump()
		excluded := setLeftOut(t, f, "dup", true)
		if got := links(t, f); got["ins|2026-03-28"] != "" {
			t.Fatalf("expected match detached after ExcludeFromReports=true, got %+v", got)
		}
		if got := item(t, f, "ins").NextDue; !got.Equal(day(3, 28)) {
			t.Fatalf("expected NextDue rewound to 2026-03-28, got %s", got.Format(time.DateOnly))
		}

		// Undo and Redo restore exact bytes.
		undone, err := f.Undo(t.Context(), excluded)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(beforeExclude, f.Store.Dump()) {
			t.Fatal("Undo of ExcludeFromReports=true did not restore exact bytes")
		}
		if _, err := f.Undo(t.Context(), undone); err != nil {
			t.Fatal(err)
		}
		if got := links(t, f); got["ins|2026-03-28"] != "" {
			t.Fatalf("expected match detached after Redo, got %+v", got)
		}

		// Un-excluding re-matches dup cleanly when no other payment took the due date.
		setLeftOut(t, f, "dup", false)
		if got := links(t, f); got["ins|2026-03-28"] != "dup" {
			t.Fatalf("expected dup re-matched after ExcludeFromReports=false, got %+v", got)
		}

		// Excluding again and adding the real payment matches real.
		setLeftOut(t, f, "dup", true)
		f.Clock.Set(day(4, 2).Add(12 * time.Hour))
		arrive(t, f, "real", day(4, 2), "Insurance", -600_00)
		if got := links(t, f); got["ins|2026-03-28"] != "real" {
			t.Fatalf("expected real matched to ins|2026-03-28, got %+v", got)
		}
	})

	t.Run("real already present when dup is excluded", func(t *testing.T) {
		ins := bill("ins", day(3, 28))
		ins.Label, ins.Amount, ins.Cadence = "Insurance", usd(-600_00), domain.CadenceYearly
		ins.SmoothIntoBudgets, ins.FirstDue, ins.CreatedAt = true, day(3, 28), day(1, 2)
		f, _ := setup(t, ins)

		f.Clock.Set(day(3, 28).Add(12 * time.Hour))
		arrive(t, f, "dup", day(3, 28), "Insurance", -600_00)
		f.Clock.Set(day(4, 2).Add(12 * time.Hour))
		arrive(t, f, "real", day(4, 2), "Insurance", -600_00)
		if got := links(t, f); got["ins|2026-03-28"] != "dup" {
			t.Fatalf("expected dup matched first, got %+v", got)
		}

		setLeftOut(t, f, "dup", true)
		if got := links(t, f); got["ins|2026-03-28"] != "real" {
			t.Fatalf("expected real matched immediately after excluding dup, got %+v", got)
		}
	})

	t.Run("matched loan transfer excluded lets real transfer match", func(t *testing.T) {
		car := bill("car", day(3, 28))
		car.Label, car.Amount, car.Cadence = "Car Loan", usd(-600_00), domain.CadenceYearly
		car.PaysAccountID, car.SmoothIntoBudgets, car.FirstDue, car.CreatedAt = "loan", true, day(3, 28), day(1, 2)
		f, _ := setup(t, car)
		mustDo(t, f, func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.Accounts, domain.Account{
				ID: "loan", Name: "Car Loan", Type: domain.TypeLoan, Class: domain.ClassLiability,
				LiabilitySign: domain.LiabilityNegativeOwed, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
				Currency: "USD", OpeningBalance: usd(-10000_00), BalanceAsOf: day(1, 1),
			})
		})
		f.Clock.Set(day(3, 28).Add(12 * time.Hour))
		mustDo(t, f, func(tx *kernel.Tx) error {
			if err := kernel.Create(tx, kernel.Transactions, domain.Transaction{
				ID: "dup-out", AccountID: "chk", Date: day(3, 28), Amount: usd(-600_00),
				Payee: "Car Loan", TransferAccountID: "loan", TransferGroupID: "g-dup",
			}); err != nil {
				return err
			}
			return kernel.Create(tx, kernel.Transactions, domain.Transaction{
				ID: "dup-in", AccountID: "loan", Date: day(3, 28), Amount: usd(600_00),
				Payee: "Car Loan", TransferAccountID: "chk", TransferGroupID: "g-dup",
			})
		})
		if got := links(t, f); got["car|2026-03-28"] != "dup-out" {
			t.Fatalf("expected dup-out matched, got %+v", got)
		}
		setLeftOut(t, f, "dup-out", true)
		if got := links(t, f); got["car|2026-03-28"] != "" {
			t.Fatalf("expected dup-out detached after ExcludeFromReports=true, got %+v", got)
		}
		f.Clock.Set(day(4, 2).Add(12 * time.Hour))
		mustDo(t, f, func(tx *kernel.Tx) error {
			if err := kernel.Create(tx, kernel.Transactions, domain.Transaction{
				ID: "real-out", AccountID: "chk", Date: day(4, 2), Amount: usd(-600_00),
				Payee: "Car Loan", TransferAccountID: "loan", TransferGroupID: "g-real",
			}); err != nil {
				return err
			}
			return kernel.Create(tx, kernel.Transactions, domain.Transaction{
				ID: "real-in", AccountID: "loan", Date: day(4, 2), Amount: usd(600_00),
				Payee: "Car Loan", TransferAccountID: "chk", TransferGroupID: "g-real",
			})
		})
		if got := links(t, f); got["car|2026-03-28"] != "real-out" {
			t.Fatalf("expected real-out matched after dup-out excluded, got %+v", got)
		}
	})
}

// TestLeavingOutMatchedPaymentOnStoppedSpreadBillLetsGoInHistory verifies F1:
// marking a matched manual payment ExcludeFromReports=true after Cancel, Pause, or Remove
// drops the match, runs letGoStopped so the due date is released in History, and Undo/Redo
// restore exact bytes.
func TestLeavingOutMatchedPaymentOnStoppedSpreadBillLetsGoInHistory(t *testing.T) {
	for _, action := range []string{"cancel", "pause", "remove"} {
		t.Run(action, func(t *testing.T) {
			ins := bill("ins", day(2, 28))
			ins.Label, ins.Amount, ins.Cadence = "Insurance", usd(-600_00), domain.CadenceYearly
			ins.SmoothIntoBudgets, ins.FirstDue, ins.CreatedAt = true, day(2, 28), day(1, 2)
			f, api := setup(t, ins)

			f.Clock.Set(day(2, 28).Add(12 * time.Hour))
			arrive(t, f, "man-pay", day(2, 28), "Insurance", -600_00)
			if got := links(t, f); got["ins|2026-02-28"] != "man-pay" {
				t.Fatalf("expected manual payment matched to ins|2026-02-28, got %+v", got)
			}

			f.Clock.Set(day(3, 5).Add(12 * time.Hour))
			switch action {
			case "cancel":
				if _, err := api.Cancel(t.Context(), "Insurance"); err != nil {
					t.Fatal(err)
				}
			case "pause":
				if _, err := api.Pause(t.Context(), "ins", true); err != nil {
					t.Fatal(err)
				}
			case "remove":
				if _, err := api.Remove(t.Context(), "ins"); err != nil {
					t.Fatal(err)
				}
			}

			f.Clock.Set(day(3, 6).Add(12 * time.Hour))
			beforeExclude := f.Store.Dump()
			excluded := setLeftOut(t, f, "man-pay", true)

			if got := links(t, f); got["ins|2026-02-28"] != "" {
				t.Fatalf("%s: expected match detached after ExcludeFromReports=true, got %+v", action, got)
			}
			got := item(t, f, "ins")
			if _, owned := domain.BillVersions(got.History).OwnerOf(day(2, 28)); owned {
				t.Fatalf("%s: due date 2026-02-28 still owned in history after ExcludeFromReports=true: %+v", action, got.History)
			}
			if n := len(got.History); n == 0 || !slices.ContainsFunc(got.History[n-1].LetGo, day(2, 28).Equal) {
				t.Fatalf("%s: expected 2026-02-28 in LetGo, got %+v", action, got.History)
			}

			// Undo and Redo restore exact bytes.
			undone, err := f.Undo(t.Context(), excluded)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(beforeExclude, f.Store.Dump()) {
				t.Fatalf("%s: Undo of ExcludeFromReports=true did not restore exact bytes", action)
			}
			if _, err := f.Undo(t.Context(), undone); err != nil {
				t.Fatal(err)
			}
			gotAfterRedo := item(t, f, "ins")
			if _, owned := domain.BillVersions(gotAfterRedo.History).OwnerOf(day(2, 28)); owned {
				t.Fatalf("%s: after Redo, due date 2026-02-28 still owned: %+v", action, gotAfterRedo.History)
			}
		})
	}
}

// TestLeavingOutBookedRecurringTransactionKeepsBookedKey ensures toggling ExcludeFromReports
// on a booked recurring transaction does not erase its BookedKey (reopenBooked stays delete-only).
func TestLeavingOutBookedRecurringTransactionKeepsBookedKey(t *testing.T) {
	rent := bill("rent", day(3, 1))
	rent.Label, rent.Amount, rent.Autopost = "Rent", usd(-1000_00), true
	f, api := setup(t, rent)
	f.Clock.Set(day(3, 1).Add(12 * time.Hour))
	if _, err := api.PostDue(t.Context()); err != nil {
		t.Fatal(err)
	}
	txns, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) ([]domain.Transaction, error) {
		return kernel.List(r, kernel.Transactions)
	})
	if err != nil || len(txns) != 1 {
		t.Fatalf("expected 1 booked transaction, got %d (%v)", len(txns), err)
	}
	key := bills.BookedKey("rent", day(3, 1))
	beforeVal, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (string, error) {
		v, _, err := kernel.Value(r, kernel.Values, key)
		return v, err
	})
	if err != nil || beforeVal == "" {
		t.Fatalf("expected BookedKey %q to be set after PostDue (got %q, err=%v)", key, beforeVal, err)
	}
	setLeftOut(t, f, txns[0].ID, true)
	afterVal, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (string, error) {
		v, _, err := kernel.Value(r, kernel.Values, key)
		return v, err
	})
	if err != nil || afterVal != beforeVal {
		t.Fatalf("BookedKey changed after ExcludeFromReports=true: got %q (err=%v), want %q", afterVal, err, beforeVal)
	}
}
