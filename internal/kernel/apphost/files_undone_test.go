// SPDX-License-Identifier: MIT

package apphost_test

import (
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

const (
	septFile  = "Date,Description,Amount\n2026-09-03,STORE,-100.00\n2026-09-20,GYM,-30.00\n2026-09-22,TAXI,-9.00\n"
	laterFile = "Date,Description,Amount\n2026-09-20,GYM,-30.00\n2026-09-22,TAXI,-9.00\n2026-09-25,BUS,-3.00\n"
)

// undoInActivity takes a change back on the Activity page, or puts it back when it is undone.
func (e *c52Env) undoInActivity(changeID string) kernel.Receipt {
	e.t.Helper()
	plan, err := e.host.Activity.Plan(e.ctx, changeID)
	if err != nil {
		e.t.Fatal(err)
	}
	receipt, err := e.host.Activity.Undo(e.ctx, changeID, plan.Stamp)
	if err != nil {
		e.t.Fatalf("%v (%+v)", err, plan)
	}
	for _, b := range plan.Balances {
		if got := e.balance(b.AccountID); !b.Owed && got != b.After.Amount {
			e.t.Errorf("%s holds %d, the page had promised %v", b.Account, got, b.After)
		}
	}
	return receipt
}

// again puts an Undo of this change back and undoes it once more: exactly the records from before, and then
// exactly those from after the first Undo.
func (e *c52Env) again(changeID string, before, after map[string]any) {
	e.t.Helper()
	for i, want := range []map[string]any{before, after} {
		e.now = e.now.Add(time.Minute)
		e.undoInActivity(changeID)
		if got := e.stored(); !reflect.DeepEqual(got, want) {
			e.t.Errorf("%s\n was %v\n is %v", []string{"Redo", "a second Undo"}[i], want, got)
		}
	}
}

// imports adds a file and returns the receipt.
func (e *c52Env) imports(id, data string) kernel.Receipt {
	e.t.Helper()
	e.now = e.now.Add(time.Minute)
	r := e.readFile(id, data)
	receipt, err := e.host.Documents.Add(e.ctx, id, r.Stamp)
	e.done(receipt, err)
	return receipt
}

// trail returns what is saved about the lines of an import, which stored leaves out.
func (e *c52Env) trail(id string) string {
	e.t.Helper()
	all, err := e.app.Store().Snapshot()
	if err != nil {
		e.t.Fatal(err)
	}
	return all.KV["cashflux:import-lines:"+id]
}

// booked returns the import of each payment by its text.
func (e *c52Env) booked() map[string]string {
	out := map[string]string{}
	for _, t := range e.app.Transactions() {
		out[t.Desc] += t.SourceDocID
	}
	return out
}

// An import that is undone in Activity after a later file listed some of the same days leaves what the later
// file has too, just like "Take back": the payment, the bill that it pays, and what somebody changed about it.
func TestUndoingAnImportLeavesWhatALaterFileHas(t *testing.T) {
	e := joinHome(t)
	e.done(e.host.Recurring.Add(e.ctx, recurring.Draft{ID: "gym", Name: "Gym", Amount: money.New(-30_00, "USD"), Cadence: domain.CadenceMonthly,
		NextDue: sept(20), AccountID: "a", CategoryID: "shop"}))
	first := e.imports("one", septFile)
	paid := kernel.TxnLinks.Table()
	if !slices.ContainsFunc(first.Changes, func(c kernel.Change) bool { return c.Table == paid }) {
		t.Fatalf("the file does not pay the bill: %+v", first.Changes)
	}
	e.imports("two", laterFile)
	if got, want := e.booked(), (map[string]string{"STORE": "one", "GYM": "one", "TAXI": "one", "BUS": "two"}); !reflect.DeepEqual(got, want) {
		t.Fatalf("booked %v, want %v", got, want)
	}
	before := e.stored()

	e.now = e.now.Add(time.Minute)
	undo := e.undoInActivity(first.EntryID)
	want := map[string]string{"GYM": "two", "TAXI": "two", "BUS": "two"}
	if got := e.booked(); !reflect.DeepEqual(got, want) {
		t.Fatalf("after the Undo %v is booked, want %v", got, want)
	}
	if !slices.ContainsFunc(undo.Notices, func(n kernel.Notice) bool {
		return n.Code == documents.NoticePassed && reflect.DeepEqual(n.Args, []any{2})
	}) {
		t.Errorf("nobody says that two payments stay: %+v", undo.Notices)
	}
	links := e.app.TxnLinks()
	if len(links) != 1 || links[0].RecurringID != "gym" {
		t.Errorf("the bill is not paid any more: %+v", links)
	}
	e.again(first.EntryID, before, e.stored())
}

// Without a later file an Undo restores what was stored, and nobody hears of payments that stay.
func TestUndoingAnImportAtOnceIsExact(t *testing.T) {
	e := joinHome(t)
	before := e.stored()
	first := e.imports("one", septFile)
	if undo := e.undoInActivity(first.EntryID); len(undo.Notices) > 0 {
		t.Errorf("got notices %+v", undo.Notices)
	}
	if got := e.stored(); !reflect.DeepEqual(got, before) {
		t.Errorf("was %v\n is %v", before, got)
	}
}

// What passed to the later file goes with that one, when it is undone too. A payment that somebody changed by then
// stays, and nobody loses it without a word.
func TestUndoingBothImportsLeavesNothing(t *testing.T) {
	for name, changed := range map[string]bool{"untouched": false, "changed by hand": true} {
		t.Run(name, func(t *testing.T) {
			e := joinHome(t)
			empty := e.stored()
			first := e.imports("one", septFile)
			second := e.imports("two", laterFile)
			e.undoInActivity(first.EntryID)
			want, notices := map[string]string{}, []kernel.Notice{{Code: documents.NoticeTakenBack, Args: []any{2}}}
			if changed {
				e.rename("GYM", "Gym for two")
				want["GYM"] = ""
				notices = []kernel.Notice{{Code: documents.NoticeTakenBack, Args: []any{1}}, {Code: "documents.notice.kept", Args: []any{1}}}
			}
			before := e.stored()
			e.now = e.now.Add(time.Minute)
			undo := e.undoInActivity(second.EntryID)
			if got := e.booked(); !reflect.DeepEqual(got, want) {
				t.Errorf("%v is left, want %v", got, want)
			}
			if !reflect.DeepEqual(undo.Notices, notices) {
				t.Errorf("notices %+v, want %+v", undo.Notices, notices)
			}
			if got := e.stored(); !changed && !reflect.DeepEqual(got, empty) {
				t.Errorf("was %v\n is %v", empty, got)
			}
			e.again(second.EntryID, before, e.stored())
		})
	}
}

// rename gives the payment with this text another payee, as a person does it.
func (e *c52Env) rename(text, payee string) {
	e.t.Helper()
	all := e.app.Transactions()
	at := slices.IndexFunc(all, func(t domain.Transaction) bool { return t.Desc == text })
	form, err := e.host.Transactions.Form(e.ctx, all[at].ID, transactions.Seed{})
	if err != nil {
		e.t.Fatal(err)
	}
	form.Edit.Payee, form.Edit.CategoryID = payee, "shop"
	e.done(e.host.Transactions.Edit(e.ctx, form.Edit))
}

// A transfer stays whole when the later file has the side of its own account, and also when that file had only
// joined a payment that was there.
func TestUndoingAnImportKeepsATransferOfALaterFile(t *testing.T) {
	const line = "2026-09-03,STORE,-100.00"
	for name, joins := range map[string]bool{"both sides from the file": false, "the other side was there": true} {
		t.Run(name, func(t *testing.T) {
			e := joinHome(t)
			if joins {
				amount := money.New(100_00, "USD")
				e.done(e.host.Transactions.Add(e.ctx, transactions.Draft{ID: "in", AccountID: "sav", Day: sept(3), Payee: "Came in", Amount: &amount, ComesIn: true, CategoryID: "pay"}))
			}
			r := e.readFile("one", "Date,Description,Amount\n"+line+"\n2026-09-05,TEA,-4.00\n")
			moved := documents.Decision{Kind: documents.Transfer, AccountID: "sav"}
			if joins {
				moved = documents.Decision{Kind: documents.Transfer, TransactionID: "in"}
			}
			lines := slices.Concat(r.Lines.New, r.Lines.Need)
			at := slices.IndexFunc(lines, func(l documents.Line) bool { return l.Text == "STORE" })
			e.done(e.host.Documents.Decide(e.ctx, "one", moved, lines[at].ID))
			r, err := e.host.Documents.Review(e.ctx, "one")
			if err != nil {
				t.Fatal(err)
			}
			first, err := e.host.Documents.Add(e.ctx, "one", r.Stamp)
			e.done(first, err)
			whole := e.app.Transactions()
			e.imports("two", "Date,Description,Amount\n"+line+"\n")
			if n := len(e.app.Transactions()); n != len(whole) {
				t.Fatalf("the later file booked the transfer again: %d transactions, want %d", n, len(whole))
			}
			before := e.stored()
			e.now = e.now.Add(time.Minute)
			e.undoInActivity(first.EntryID)
			sides := e.app.Transactions()
			if len(sides) != 2 || !sides[0].IsTransfer() || sides[0].TransferGroupID != sides[1].TransferGroupID {
				t.Fatalf("the transfer is not whole: %+v", sides)
			}
			if a, sav := e.balance("a"), e.balance("sav"); a != 900_00 || sav != 1100_00 {
				t.Errorf("Checking holds %d and Savings %d", a, sav)
			}
			e.again(first.EntryID, before, e.stored())
		})
	}
}

// Three files have one payment. It goes from one to the next, and the last Undo takes it out.
func TestUndoingThreeImportsOneAfterTheOther(t *testing.T) {
	e := joinHome(t)
	empty := e.stored()
	const gym = "Date,Description,Amount\n2026-09-20,GYM,-30.00\n"
	files := []string{"one", "two", "three"}
	var added []string
	for i, id := range files {
		added = append(added, e.imports(id, fmt.Sprintf("%s2026-09-%d,TAXI %s,-%d.00\n", gym, 5*i+5, id, 7*i+8)).EntryID)
	}
	for i, id := range added {
		before := e.stored()
		e.now = e.now.Add(time.Minute)
		e.undoInActivity(id)
		left := 0
		for _, t := range e.app.Transactions() {
			if t.Desc == "GYM" {
				left++
			}
		}
		if want := min(1, len(files)-1-i); left != want {
			t.Errorf("after the Undo of %s the payment is there %d times, want %d", files[i], left, want)
		}
		e.again(id, before, e.stored())
	}
	if got := e.stored(); !reflect.DeepEqual(got, empty) {
		t.Errorf("was %v\n is %v", empty, got)
	}
}

// Taking an import back can be undone and done again as well. A file that was added in between keeps its payments.
func TestDoingATakeBackAgainLeavesWhatALaterFileHas(t *testing.T) {
	e := joinHome(t)
	e.imports("one", septFile)
	back := e.takeBack("one")
	e.now = e.now.Add(time.Minute)
	e.undoInActivity(back.EntryID)
	e.imports("two", laterFile)
	before := e.stored()
	e.now = e.now.Add(time.Minute)
	e.undoInActivity(back.EntryID)
	if got, want := e.booked(), (map[string]string{"GYM": "two", "TAXI": "two", "BUS": "two"}); !reflect.DeepEqual(got, want) {
		t.Errorf("%v is booked, want %v", got, want)
	}
	e.again(back.EntryID, before, e.stored())
}

// A payment that goes with an Undo was not deleted by anybody. The next file that has it brings it without a
// question, also when another file had found it and was taken back.
func TestAnUndoneImportIsNoDeletedPayment(t *testing.T) {
	e := joinHome(t)
	first := e.imports("one", septFile)
	e.imports("two", laterFile)
	e.takeBack("two")
	e.now = e.now.Add(time.Minute)
	e.undoInActivity(first.EntryID)
	if got := e.booked(); len(got) > 0 {
		t.Fatalf("%v is left", got)
	}
	e.now = e.now.Add(time.Minute)
	if r := e.readFile("three", laterFile); len(r.Lines.New) != 3 || len(r.Lines.Need) != 0 {
		t.Errorf("the next file asks about payments that nobody deleted: %+v", r.Lines)
	}
}

// A transfer that somebody had made of the payment goes with the import, and with it the side that this made in the other
// account. What stays, because a later file has it, is a payment of its own and spending, not half of a transfer.
func TestUndoingAnImportLeavesNoHalfOfATransfer(t *testing.T) {
	e := joinHome(t)
	first := e.imports("one", septFile)
	at := slices.IndexFunc(e.app.Transactions(), func(t domain.Transaction) bool { return t.Desc == "GYM" })
	gym, arrives := e.app.Transactions()[at], money.New(30_00, "USD")
	e.done(e.host.Transactions.MakeTransfer(e.ctx, transactions.Pairing{Transaction: e.refOf(gym.ID), NewID: "arrived", AccountID: "sav", Received: &arrives}))
	e.imports("two", laterFile)
	before := e.stored()

	e.now = e.now.Add(time.Minute)
	e.undoInActivity(first.EntryID)
	left, there, err := e.app.Store().GetTransaction(gym.ID)
	if err != nil || !there || left.IsTransfer() || left.TransferGroupID != "" || left.SourceDocID != "two" || left.Amount != gym.Amount {
		t.Errorf("%+v stays of the transfer, %v", left, err)
	}
	if a, sav := e.balance("a"), e.balance("sav"); a != 1000_00-42_00 || sav != 1000_00 {
		t.Errorf("Checking holds %d and Savings %d", a, sav)
	}
	e.again(first.EntryID, before, e.stored())
}

// Taking an import back left a payment that somebody had changed. It belongs to no file then, also after the take-back was
// undone and done again, whatever a file that was added in between says.
func TestDoingATakeBackAgainLeavesAKeptPaymentAlone(t *testing.T) {
	e := joinHome(t)
	e.imports("one", septFile)
	e.rename("GYM", "Gym for two")
	back, err := e.host.Documents.TakeBack(e.ctx, "one", documents.ChangedKeep)
	e.done(back, err)
	e.imports("two", laterFile)
	kept, trail := e.stored(), e.trail("two")

	e.now = e.now.Add(time.Minute)
	e.undoInActivity(back.EntryID)
	e.again(back.EntryID, kept, e.stored())
	e.undoInActivity(back.EntryID)
	if got := e.trail("two"); got != trail {
		t.Errorf("the later file says\n%s\nabout its lines, and said\n%s", got, trail)
	}
	e.done(e.host.Documents.TakeBack(e.ctx, "two", documents.ChangedRemove))
	if got, want := e.booked(), (map[string]string{"GYM": ""}); !reflect.DeepEqual(got, want) {
		t.Errorf("%v is booked, want %v", got, want)
	}
}

// A payment was pending, the next file gave it its final amount, and a later one has that amount too. Undoing the file
// in the middle leaves what the later one says, and undoing that as well what the first one says.
func TestUndoingTheFileThatSettledAPayment(t *testing.T) {
	const head = "Date,Description,Amount,Status\n"
	const final, bus = "2026-09-14,ROMA TRATTORIA,-48.00,Posted\n", "2026-09-25,BUS,-3.00,Posted\n"
	e := joinHome(t)
	e.imports("one", head+"2026-09-14,ROMA TRATTORIA,-40.00,Pending\n")
	amount := func(want int64) {
		t.Helper()
		var got []int64
		for _, p := range e.app.Transactions() {
			if p.Desc == "ROMA TRATTORIA" {
				got = append(got, p.Amount.Amount)
			}
		}
		if !slices.Equal(got, []int64{want}) {
			t.Fatalf("the payment has %v, want %d", got, want)
		}
	}
	settle := func(id, data string) kernel.Receipt {
		t.Helper()
		e.now = e.now.Add(time.Minute)
		r := e.readFile(id, data)
		e.done(e.host.Documents.Decide(e.ctx, id, documents.Decision{Kind: documents.Same}, r.Lines.Need[0].ID))
		r, err := e.host.Documents.Review(e.ctx, id)
		e.done(kernel.Receipt{}, err)
		added, err := e.host.Documents.Add(e.ctx, id, r.Stamp)
		e.done(added, err)
		amount(-48_00)
		return added
	}
	booked := e.stored()
	second := settle("two", head+final)
	e.undoInActivity(second.EntryID)
	amount(-40_00)
	if booked["transactions"] == nil || !reflect.DeepEqual(e.stored()["transactions"], booked["transactions"]) {
		t.Error("the Undo of the second file is not exact")
	}

	second = settle("middle", head+final+"2026-09-15,SHOP,-7.00,Posted\n")
	third := e.imports("three", head+final+bus)
	before := e.stored()
	e.now = e.now.Add(time.Minute)
	e.undoInActivity(second.EntryID)
	amount(-48_00)
	e.again(second.EntryID, before, e.stored())
	e.now = e.now.Add(time.Minute)
	e.undoInActivity(third.EntryID)
	amount(-40_00)
}
