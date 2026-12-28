// SPDX-License-Identifier: MIT

package apphost_test

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
)

// saysOf sets the balance of Checking for a day of September.
func (e *c52Env) saysOf(day int, minor int64) kernel.Receipt {
	e.t.Helper()
	e.now = e.now.Add(time.Minute)
	receipt, err := e.host.Accounts.SetBalance(e.ctx, "a", accounts.BalanceUpdate{
		EntryID: kernel.NewID(), Target: money.New(minor, "USD"), Day: sept(day), Description: newValue})
	e.done(receipt, err)
	return receipt
}

func (e *c52Env) account(id string) domain.Account {
	e.t.Helper()
	for _, a := range e.app.Accounts() {
		if a.ID == id {
			return a
		}
	}
	e.t.Fatalf("no account %s", id)
	return domain.Account{}
}

// heldOn is what the books say that Checking held at the end of a day of September.
func (e *c52Env) heldOn(day int) int64 {
	e.t.Helper()
	held, err := ledger.BalanceThrough(e.account("a"), e.app.Transactions(), sept(day))
	if err != nil {
		e.t.Fatal(err)
	}
	return held.Amount
}

func (e *c52Env) heldAll(where string, want map[int]int64) {
	e.t.Helper()
	for day, minor := range want {
		if got := e.heldOn(day); got != minor {
			e.t.Errorf("%s: Checking held %d on Sep %d, want %d", where, got, day, minor)
		}
	}
}

func (e *c52Env) corrections() (out []domain.Transaction) {
	for _, t := range e.app.Transactions() {
		if t.IsBalanceCheckpoint() {
			out = append(out, t)
		}
	}
	return out
}

// Whatever the order: each day of which somebody said the balance has it, what is entered for an earlier day later was in it
// already, and everything can be taken back one by one and exactly.
func TestEachDayKeepsTheBalanceThatWasSaid(t *testing.T) {
	for seed := range uint64(12) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			random := rand.New(rand.NewPCG(seed, 17))
			e := joinHome(t)
			today := e.now.Day()
			said, typed := map[int]int64{}, 0
			type step struct {
				id     string
				before map[string]any
			}
			var steps []step
			for i := range 30 {
				before, day := e.stored(), 1+random.IntN(today)
				var receipt kernel.Receipt
				var err error
				if random.IntN(2) == 0 {
					said[day] = int64(random.IntN(9000_00)) - 1000_00
					receipt = e.saysOf(day, said[day])
				} else {
					e.now = e.now.Add(time.Minute)
					typed++
					receipt, err = e.host.Transactions.Add(e.ctx, transactions.Draft{ID: fmt.Sprint("typed", i), AccountID: "a",
						Day: sept(day), Payee: "Store", CategoryID: "food", Amount: c52Money(int64(1+random.IntN(90_00)), "USD")})
					e.done(receipt, err)
					if _, named := said[day]; named && day == today {
						said[day] = e.heldOn(day) // what is typed for today happened after somebody looked
					}
				}
				steps = append(steps, step{receipt.EntryID, before})
				e.heldAll(fmt.Sprint("step ", i), said)
			}
			for i := len(steps) - 1; i >= 0; i-- {
				e.now = e.now.Add(time.Minute)
				e.undoInActivity(steps[i].id)
				if got := e.stored(); !reflect.DeepEqual(got, steps[i].before) {
					t.Fatalf("the Undo of step %d is not exact\n was %v\n is %v", i, steps[i].before, got)
				}
			}
		})
	}
}

// The bank's file has what a correction stood in for. The balance of its day stays, and only what the file does not
// explain is left of the correction. An Undo of either one leaves the other as it is.
func TestAFileTakesTheCorrectionsPlace(t *testing.T) {
	e := joinHome(t)
	set := e.saysOf(23, 850_00)
	e.now = e.now.Add(time.Minute)
	untouched := e.stored()
	file := e.imports("one", septFile) // $139.00 until Sep 22
	e.heldAll("with the file", map[int]int64{22: 861_00, 23: 850_00, 30: 850_00})
	if left := e.corrections(); len(left) != 1 || left[0].Amount.Amount != -11_00 {
		t.Errorf("the corrections are %+v", left)
	}
	with := e.stored()

	e.now = e.now.Add(time.Minute)
	e.undoInActivity(file.EntryID)
	if got := e.stored(); !reflect.DeepEqual(got, untouched) {
		t.Errorf("Undo of the file\n was %v\n is %v", untouched, got)
	}
	e.undoInActivity(file.EntryID)

	plan, err := e.host.Activity.Plan(e.ctx, set.EntryID)
	if err != nil || len(plan.Also) != 0 {
		t.Fatalf("taking back the balance takes %v along, %v", plan.Also, err)
	}
	e.undoInActivity(set.EntryID)
	e.heldAll("without the balance", map[int]int64{23: 861_00})
	if left := e.corrections(); len(left) != 0 {
		t.Errorf("%+v is left", left)
	}
	e.undoInActivity(set.EntryID)
	if got := e.stored(); !reflect.DeepEqual(got, with) {
		t.Errorf("Redo of the balance\n was %v\n is %v", with, got)
	}
}

// Two entries for days before a balance that was said change the same correction. Taking back the first one leaves the other.
func TestTheUndoOfAnEntryLeavesOthersThatACorrectionStoodInFor(t *testing.T) {
	e := joinHome(t)
	e.saysOf(23, 850_00)
	first, err := e.host.Transactions.Add(e.ctx, transactions.Draft{ID: "first", AccountID: "a", Day: sept(5), Payee: "Store", CategoryID: "food", Amount: c52Money(10_00, "USD")})
	e.done(first, err)
	e.now = e.now.Add(time.Minute)
	e.pay("second", 6, -20_00, "food")
	e.now = e.now.Add(time.Minute)
	e.undoInActivity(first.EntryID)
	e.heldAll("without the first", map[int]int64{5: 1000_00, 6: 980_00, 23: 850_00})
}

// A correction that somebody changes in the list of transactions says another balance, and one that is deleted none.
func TestACorrectionInTheListSaysTheBalance(t *testing.T) {
	e := joinHome(t)
	e.saysOf(10, 900_00)
	first := e.corrections()[0]
	e.saysOf(20, 800_00)
	e.exactly("changed", func() (kernel.Receipt, error) {
		form, err := e.host.Transactions.Form(e.ctx, first.ID, transactions.Seed{})
		if err != nil {
			t.Fatal(err)
		}
		form.Edit.Amount = c52Money(150_00, "USD")
		return e.host.Transactions.Edit(e.ctx, form.Edit)
	})
	e.exactly("an entry", func() (kernel.Receipt, error) {
		return e.host.Transactions.Add(e.ctx, transactions.Draft{ID: "tea", AccountID: "a", Day: sept(9), Payee: "Store", CategoryID: "food", Amount: c52Money(5_00, "USD")})
	})
	e.heldAll("changed", map[int]int64{10: 850_00, 20: 800_00})

	e.exactly("deleted", func() (kernel.Receipt, error) {
		return e.host.Transactions.Remove(e.ctx, []transactions.Ref{e.refOf(first.ID)})
	})
	e.heldAll("deleted", map[int]int64{10: 995_00, 20: 800_00})
	e.pay("cake", 9, -5_00, "food")
	e.heldAll("deleted", map[int]int64{10: 990_00, 20: 800_00})
}

// A household of an earlier version has corrections of which the account knows nothing. They hold the balance of their
// day as well, also when another day is set.
func TestACorrectionOfAnEarlierVersionHoldsItsDay(t *testing.T) {
	e := joinHome(t)
	e.saysOf(20, 800_00)
	e.write(func(tx *kernel.Tx) error {
		a, err := kernel.Require(tx, kernel.Accounts, "a")
		if err != nil {
			return err
		}
		a.SaidBalances = nil
		return kernel.Put(tx, kernel.Accounts, a)
	})
	e.pay("tea", 9, -5_00, "food")
	e.heldAll("after an entry", map[int]int64{9: 995_00, 20: 800_00})
	e.saysOf(10, 700_00)
	e.pay("cake", 9, -5_00, "food")
	e.heldAll("after another day", map[int]int64{10: 700_00, 20: 800_00})
}

// The balance of a past day says nothing about today: the account counts as checked on that day, and one that was checked
// later stays so.
func TestABalanceOfAPastDayIsNoCheckToday(t *testing.T) {
	e := joinHome(t)
	checked := e.account("a").BalanceAsOf
	e.saysOf(20, 800_00)
	if got := e.account("a").BalanceAsOf; !got.Equal(checked) && !got.Equal(sept(20)) {
		t.Errorf("checked on %v", got)
	}
	e.saysOf(e.now.Day(), 700_00)
	now := e.account("a").BalanceAsOf
	if !now.Equal(e.now) {
		t.Errorf("checked at %v, not now", now)
	}
	e.saysOf(21, 750_00)
	if got := e.account("a").BalanceAsOf; !got.Equal(now) {
		t.Errorf("checked at %v, not still at %v", got, now)
	}
}

// The form names the day from which on nothing changes.
func TestTheFormNamesTheDayFromWhichNothingChanges(t *testing.T) {
	e := joinHome(t)
	e.saysOf(20, 800_00)
	for day, until := range map[int]time.Time{10: sept(20), 20: {}, 21: {}} {
		got, err := e.host.Accounts.PreviewBalance(e.ctx, "a", accounts.BalanceUpdate{Target: money.New(1, "USD"), Day: sept(day)})
		if err != nil || !got.Until.Equal(until) {
			t.Errorf("Sep %d: until %v, %v; want %v", day, got.Until, err, until)
		}
	}
}

// What was entered for a day before one of which somebody said the balance was in that balance. So it changes nothing about
// today, and whoever shows a change beforehand says so: a transfer, a file and joining two copies of a payment.
func TestWhatIsShownBeforehandKnowsWhatWasSaid(t *testing.T) {
	e := joinHome(t)
	e.pay("twice", 9, -30_00, "food")
	e.pay("copy", 9, -30_00, "food")
	e.saysOf(20, 800_00)
	e.now = e.now.Add(time.Minute)

	move := accounts.Transfer{ID: "move", FromAccountID: "a", ToAccountID: "sav", Amount: money.New(50_00, "USD"), Day: sept(12), Description: "Move"}
	shown, err := e.host.Accounts.PreviewTransfer(e.ctx, move)
	if err != nil || shown.From.Before.Amount != 800_00 || shown.From.After.Amount != 800_00 || !shown.From.Change.IsZero() || shown.To.Change.Amount != 50_00 {
		t.Errorf("the transfer shows %+v and %+v, %v", shown.From, shown.To, err)
	}
	move.Shown = &shown
	if _, err := e.host.Accounts.Transfer(e.ctx, move); err != nil {
		t.Error(err)
	}
	e.heldAll("after the transfer", map[int]int64{20: 800_00, 30: 800_00})

	file := e.readFile("file", "Date,Description,Amount\n2026-09-11,BAKERY,-7.00\n2026-09-25,CINEMA,-9.00\n")
	if file.Sums.Before.Amount != 800_00 || file.Sums.After.Amount != 791_00 {
		t.Errorf("the review shows %v and %v", file.Sums.Before, file.Sums.After)
	}
	e.addFile("file")
	e.heldAll("after the file", map[int]int64{20: 800_00, 30: 791_00})

	group, err := e.host.Duplicates.Compare(e.ctx, "twice", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, effect := range group.Effects {
		t.Errorf("joining the copies shows %+v", effect)
	}
	e.done(e.host.Duplicates.Merge(e.ctx, duplicates.Merge{Group: group.Entries, TickedIDs: group.Ticked}))
	e.heldAll("after joining", map[int]int64{20: 800_00, 30: 791_00})
}
