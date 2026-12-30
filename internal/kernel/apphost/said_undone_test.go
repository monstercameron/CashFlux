// SPDX-License-Identifier: MIT

package apphost_test

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/provisional"
)

// ofAnEarlierVersion gives Checking corrections of which the account knows nothing. An earlier version, or two devices with
// it, could leave several on one day.
func (e *c52Env) ofAnEarlierVersion(random *rand.Rand) {
	e.t.Helper()
	for i := range 1 + random.IntN(4) {
		day := sept(5 + 5*random.IntN(3))
		row, _ := provisional.New(fmt.Sprint("old", i), "a", "", 0, int64(1+random.IntN(500_00)), "USD", day, day)
		if err := e.app.Store().PutTransaction(row); err != nil {
			e.t.Fatal(err)
		}
	}
}

// saidStep does one thing at random that moves balances or says one. It returns nothing when that was not possible.
func (e *c52Env) saidStep(random *rand.Rand, i int, files map[string]bool) (what string, receipt kernel.Receipt) {
	e.t.Helper()
	day, id := 1+random.IntN(e.now.Day()), fmt.Sprint("step", i)
	amount := c52Money(int64(1+random.IntN(90_00)), "USD")
	rows := e.app.Transactions()
	var err error
	switch random.IntN(12) {
	case 0, 1, 2, 3:
		return fmt.Sprint("set ", day), e.saysOf(day, int64(random.IntN(9000_00))-1000_00)
	case 4, 5:
		what = fmt.Sprint("type ", day)
		receipt, err = e.host.Transactions.Add(e.ctx, transactions.Draft{ID: id, AccountID: "a", Day: sept(day), Payee: "Store", CategoryID: "food", Amount: amount})
	case 6, 7:
		var file strings.Builder
		file.WriteString("Date,Description,Amount\n")
		for n := range 1 + random.IntN(3) {
			fmt.Fprintf(&file, "2026-09-%02d,SHOP %d %d,-%d.00\n", 1+random.IntN(e.now.Day()), i, n, 1+random.IntN(90))
		}
		files[id], what = true, "import"
		for _, l := range e.readFile(id, file.String()).Lines.Need {
			e.done(e.host.Documents.Decide(e.ctx, id, documents.Decision{Kind: documents.Separate}, l.ID))
		}
		var r documents.Review
		if r, err = e.host.Documents.Review(e.ctx, id); err == nil {
			receipt, err = e.host.Documents.Add(e.ctx, id, r.Stamp)
		}
	case 8:
		what = "take back"
		for file := range files {
			delete(files, file)
			receipt, err = e.host.Documents.TakeBack(e.ctx, file, documents.ChangedRemove)
			break
		}
	case 9, 10:
		if len(rows) == 0 {
			return "", kernel.Receipt{}
		}
		some := rows[random.IntN(len(rows))]
		what = fmt.Sprint("change ", some.ID, " to ", day)
		if receipt, err = e.edited(some.ID, day, int64(1+random.IntN(90_00))); errors.As(err, new(*kernel.InvalidError)) {
			return "", kernel.Receipt{}
		}
	default:
		if len(rows) == 0 {
			return "", kernel.Receipt{}
		}
		some := rows[random.IntN(len(rows))]
		what = "delete " + some.ID
		receipt, err = e.host.Transactions.Remove(e.ctx, []transactions.Ref{e.refOf(some.ID)})
	}
	e.done(receipt, err)
	return what, receipt
}

// Whatever was said about a balance and came in between: an Undo leaves exactly the records that were there, and a Redo those from
// after the change. So it is for each change at once, and for all of them back to the first and forward to the last. That
// holds as well in a household of an earlier version.
func TestAnUndoOfWhatWasSaidIsExact(t *testing.T) {
	for seed := range uint64(24) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			random := rand.New(rand.NewPCG(seed, 71))
			e := joinHome(t)
			if seed%2 == 0 {
				e.ofAnEarlierVersion(random)
			}
			states, files := []map[string]any{e.stored()}, map[string]bool{}
			var done []kernel.Receipt
			var steps []string
			same := func(where string, i int) {
				t.Helper()
				if got := e.stored(); !reflect.DeepEqual(got, states[i]) {
					t.Fatalf("%s is not exact, after %v\n%s", where, steps, storedDiff(states[i], got))
				}
			}
			for i := range 16 {
				e.now = e.now.Add(time.Minute)
				what, receipt := e.saidStep(random, i, files)
				if !receipt.Changed() {
					continue
				}
				done, steps, states = append(done, receipt), append(steps, what), append(states, e.stored())
				back, err := e.host.Kernel.Undo(e.ctx, receipt)
				e.done(back, err)
				same("the Undo at once", len(done)-1)
				again, err := e.host.Kernel.Undo(e.ctx, back)
				e.done(again, err)
				same("the Redo at once", len(done))
			}
			for i := len(done) - 1; i >= 0; i-- {
				e.now = e.now.Add(time.Minute)
				e.undoInActivity(done[i].EntryID)
				same(fmt.Sprint("the Undo of step ", i), i)
				e.undoInActivity(done[i].EntryID)
				same(fmt.Sprint("the Redo of step ", i), i+1)
				e.undoInActivity(done[i].EntryID)
				same(fmt.Sprint("the second Undo of step ", i), i)
			}
		})
	}
}

// storedDiff names the records that differ.
func storedDiff(was, is map[string]any) string {
	var out strings.Builder
	for _, name := range []string{"transactions", "accounts"} {
		a, _ := was[name].([]any)
		b, _ := is[name].([]any)
		for i := range max(len(a), len(b)) {
			var x, y any
			if i < len(a) {
				x = a[i]
			}
			if i < len(b) {
				y = b[i]
			}
			if !reflect.DeepEqual(x, y) {
				fmt.Fprintf(&out, " was %v\n is  %v\n", x, y)
			}
		}
	}
	return out.String()
}
