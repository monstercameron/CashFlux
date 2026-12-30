// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

func (u *undoing) removePayment(id string) kernel.Receipt {
	u.t.Helper()
	d, err := u.h.Transactions.Transaction(u.ctx, id)
	u.ok(err)
	return u.done(u.h.Transactions.Remove(u.ctx, []transactions.Ref{{ID: id, Stamp: d.Stamp}}))
}

// Books of an earlier version hold payments that the forms of today refuse. Activity undoes what the Undo right after
// a change does, for as long as nothing touched those payments since.
func TestActivityBringsOldPaymentsBack(t *testing.T) {
	old := domain.Transaction{ID: "old", AccountID: "a", Date: aprilDay(3), Payee: "Union dues", Desc: "Union dues", Amount: dollars(-30_00)}
	filed, split, half, side, foreign, lost := old, old, old, old, old, old
	filed.CategoryID = "c-pay"
	split.CategoryID, split.Splits = "c-food", []domain.CategorySplit{{CategoryID: "c-food", Amount: dollars(-10_00)}, {CategoryID: "c-pay", Amount: dollars(-20_00)}}
	half.Splits = []domain.CategorySplit{{CategoryID: "c-food", Amount: dollars(-10_00)}}
	side.TransferAccountID, side.CategoryID = "gone", "c-food"
	foreign.Amount.Currency = "EUR"
	lost.AccountID = "gone"
	for name, payment := range map[string]domain.Transaction{
		"in a category for income": filed, "with a part in a category for income": split, "with parts that do not add up": half,
		"a transfer with one side and a category": side, "in another currency than its account": foreign, "without its account": lost,
	} {
		t.Run(name, func(t *testing.T) {
			u := newUndoing(t)
			u.category("c-other", "Other income", categories.Income)
			u.ok(u.app.Store().PutTransaction(payment))
			u.ok(u.app.AfterReversal())
			gone := u.removePayment("old")
			u.spend("bakery", "c-food", 3_20) // nothing to do with it
			if got := u.undo(gone.EntryID); got != "" {
				t.Fatalf("Activity refuses to bring it back: %q", got)
			}
			if back, found, err := u.app.Store().GetTransaction("old"); err != nil || !found || back.CategoryID != payment.CategoryID || len(back.Splits) != len(payment.Splits) {
				t.Errorf("it is not as it was: %+v, %v", back, err)
			}
			if got := u.undo(gone.EntryID); got != "" { // putting the removal back
				t.Errorf("removing it again is refused: %q", got)
			}
		})
	}
	t.Run("after its category was merged", func(t *testing.T) {
		u := newUndoing(t)
		u.category("c-other", "Other income", categories.Income)
		u.ok(u.app.Store().PutTransaction(filed))
		u.ok(u.app.AfterReversal())
		stamp, err := kernel.Query(u.ctx, u.h.Kernel, func(r kernel.Reader) (kernel.Stamp, error) { return kernel.StampOf(r, kernel.Categories, "c-pay") })
		u.ok(err)
		merged, err := u.h.Categories.Merge(u.ctx, categories.Merge{FromID: "c-pay", Stamp: stamp, Into: categories.MergeTarget{ID: "c-other"}})
		u.done(merged.Receipt, err)
		u.spend("bakery", "c-food", 3_20)
		if got := u.undo(merged.Receipt.EntryID); got != "" {
			t.Errorf("Activity refuses to take the merge back: %q", got)
		}
	})
}

// One side of a transfer was removed, and then the other. The first one alone would be a transfer with one side, which
// it never was: the message says so and names it.
func TestActivityMakesNoNewBreach(t *testing.T) {
	u := newUndoing(t)
	u.account("s", "Savings", domain.TypeSavings, 0)
	for _, side := range []domain.Transaction{
		{ID: "out", AccountID: "a", TransferAccountID: "s", Amount: dollars(-50_00)},
		{ID: "in", AccountID: "s", TransferAccountID: "a", Amount: dollars(50_00)},
	} {
		side.Date, side.Desc = aprilDay(3), "Set aside"
		u.ok(u.app.Store().PutTransaction(side))
	}
	u.ok(u.app.AfterReversal())
	remove := func(id string) kernel.Receipt {
		return u.done(u.h.Kernel.Do(u.ctx, kernel.Command{Name: "transactions.remove", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			_, err := kernel.Delete(tx, kernel.Transactions, id)
			return err
		}}))
	}
	first, second := remove("out"), remove("in")
	u.refused(first.EntryID, activity.RuleBooks+string(integrity.CheckTransferOrphan))
	if plan, err := u.h.Activity.Plan(u.ctx, first.EntryID); err != nil || len(plan.Broken.Args) != 1 || plan.Broken.Args[0] != "Set aside" {
		t.Errorf("the message does not name the transfer: %+v, %v", plan.Broken, err)
	}
	// The second one did stand alone, and with it the first one makes a whole transfer again.
	for _, r := range []kernel.Receipt{second, first} {
		if got := u.undo(r.EntryID); got != "" {
			t.Errorf("undoing the later one first is refused: %q", got)
		}
	}
}
