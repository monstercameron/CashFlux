// SPDX-License-Identifier: MIT

package apphost_test

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

// An entry for an earlier day makes the correction of a balance that was said follow it. Nobody changed anything about
// the change before, so its message still takes it back, as Activity does.
func TestTheMessageUndoesWhatOnlyTheAppWorkedOutAgain(t *testing.T) {
	e := joinHome(t)
	add := func(id string, day int) kernel.Receipt {
		e.now = e.now.Add(time.Minute)
		receipt, err := e.host.Transactions.Add(e.ctx, transactions.Draft{ID: id, AccountID: "a", Day: sept(day), Payee: "Store", CategoryID: "food", Amount: c52Money(1000, "USD")})
		e.done(receipt, err)
		return receipt
	}
	e.saysOf(10, 500_00)
	first := add("first", 4)
	add("second", 6)
	e.done(e.host.Kernel.Undo(e.ctx, first))
	there := func(id string) bool {
		return slices.ContainsFunc(e.app.Transactions(), func(row domain.Transaction) bool { return row.ID == id })
	}
	if there("first") || !there("second") {
		t.Errorf("after the Undo there is first %v and second %v", there("first"), there("second"))
	}
	if got := e.heldOn(10); got != 500_00 {
		t.Errorf("the balance that was said for the day is %d now", got)
	}
}

// After any changes, the message of each one offers its Undo exactly when it goes through, and it goes through whenever
// Activity could take back that change and no other. Both leave the same household.
func TestTheMessageAndActivityFollowOneRule(t *testing.T) {
	var offered, together, refused int
	for seed := range uint64(12) {
		random := rand.New(rand.NewPCG(seed, 173))
		e := joinHome(t)
		files := map[string]bool{}
		var done []kernel.Receipt
		for i := range 14 {
			e.now = e.now.Add(time.Minute)
			if _, receipt := e.saidStep(random, i, files); receipt.Changed() {
				done = append(done, receipt)
			}
		}
		for i, receipt := range done {
			name := fmt.Sprintf("seed %d, %s, %d of %d", seed, receipt.Command, i, len(done))
			reversal, err := kernel.Query(e.ctx, e.host.Kernel, func(r kernel.Reader) (kernel.Reversal, error) {
				return kernel.ReversalOf(r, e.now, receipt.EntryID)
			})
			if err != nil {
				t.Fatal(err)
			}
			alone := reversal.Obstacle == kernel.NoObstacle && len(reversal.Entries) == 1
			before, says := e.stored(), e.host.Kernel.Undoable(e.ctx, receipt)
			undo, err := e.host.Kernel.Undo(e.ctx, receipt)
			if (says == nil) != (err == nil) || alone && errors.Is(err, kernel.ErrConflict) || !alone && err == nil {
				t.Fatalf("%s: the message says %v, its Undo %v, and Activity would take back %d (%s)", name, says, err, len(reversal.Entries), reversal.Obstacle)
			}
			if err != nil {
				refused++
				if len(reversal.Entries) > 1 {
					together++
				}
				if got := e.stored(); !reflect.DeepEqual(got, before) {
					t.Fatalf("%s: refused, and changed something\n%s", name, storedDiff(before, got))
				}
				continue
			}
			offered++
			after := e.stored()
			e.done(e.host.Kernel.Undo(e.ctx, undo))
			if got := e.stored(); !reflect.DeepEqual(got, before) {
				t.Fatalf("%s: the Redo is not exact\n%s", name, storedDiff(before, got))
			}
			e.undoInActivity(receipt.EntryID)
			if got := e.stored(); !reflect.DeepEqual(got, after) {
				t.Fatalf("%s: Activity leaves something else\n%s", name, storedDiff(after, got))
			}
			e.undoInActivity(receipt.EntryID)
		}
	}
	if offered < 40 || together < 10 || refused < 10 {
		t.Errorf("only %d were taken back, %d refused and %d of them because of others", offered, refused, together)
	}
	t.Logf("%d taken back, %d refused, %d of them because of others", offered, refused, together)
}
