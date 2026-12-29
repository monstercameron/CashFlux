// SPDX-License-Identifier: MIT

package recurring

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// TestDeletingManualMatchedPaymentOnStoppedBillLetsGoInHistory verifies F2:
// deleting a manually entered payment matched via TxnLinkBillMatch after Cancel, Pause, or
// Remove of a spread bill releases the due date in History (LetGo) and Undo restores exact bytes.
func TestDeletingManualMatchedPaymentOnStoppedBillLetsGoInHistory(t *testing.T) {
	for _, action := range []string{"cancel", "pause", "remove"} {
		t.Run(action, func(t *testing.T) {
			ins := bill("ins", day(2, 28))
			ins.Label, ins.Amount, ins.Cadence = "Insurance", usd(-600_00), domain.CadenceYearly
			ins.SmoothIntoBudgets, ins.FirstDue, ins.CreatedAt = true, day(2, 28), day(1, 2)
			f, api := setup(t, ins)

			// Feb 28: add a manual payment that auto-matches ins|2026-02-28 via TxnLinkBillMatch.
			f.Clock.Set(day(2, 28).Add(12 * time.Hour))
			arrive(t, f, "man-pay", day(2, 28), "Insurance", -600_00)
			if got := links(t, f); got["ins|2026-02-28"] != "man-pay" {
				t.Fatalf("expected manual payment matched to ins|2026-02-28, got %+v", got)
			}

			// Mar 5: stop the bill via Cancel, Pause, or Remove.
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

			// Mar 6: delete the manual matched payment.
			f.Clock.Set(day(3, 6).Add(12 * time.Hour))
			beforeDelete := f.Store.Dump()
			deleted, err := f.Do(t.Context(), kernel.Command{Name: "test.delete", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				_, err := kernel.Delete(tx, kernel.Transactions, "man-pay")
				return err
			}})
			if err != nil {
				t.Fatal(err)
			}

			got := item(t, f, "ins")
			if _, owned := domain.BillVersions(got.History).OwnerOf(day(2, 28)); owned {
				t.Fatalf("%s: due date 2026-02-28 still owned in history after deleting manual matched payment: %+v", action, got.History)
			}
			if n := len(got.History); n == 0 || !slices.ContainsFunc(got.History[n-1].LetGo, day(2, 28).Equal) {
				t.Fatalf("%s: expected 2026-02-28 in LetGo, got %+v", action, got.History)
			}

			// Undo and Redo restore exact bytes.
			undone, err := f.Undo(t.Context(), deleted)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(beforeDelete, f.Store.Dump()) {
				t.Fatalf("%s: Undo of deleting manual matched payment did not restore exact bytes", action)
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
