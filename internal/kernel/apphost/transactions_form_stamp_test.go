// SPDX-License-Identifier: MIT

package apphost

import (
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

func (r *txnRun) openForm(id string) transactions.Form {
	r.t.Helper()
	f, err := r.h.Transactions.Form(r.ctx, id, transactions.Seed{})
	r.ok(err)
	return f
}

func (r *txnRun) txnByID(id string) (amount money.Money, note string, comesIn bool) {
	r.t.Helper()
	for _, t := range r.txns() {
		if t.ID == id {
			return t.Amount, t.Note, t.Amount.IsPositive()
		}
	}
	r.t.Fatalf("transaction %s not found", id)
	return money.Money{}, "", false
}

// Garbage F7: an open form carries a stamp covering the entry, the other half of its transfer, and
// its event, refund and purchase-group links.
func TestFormStampCatchesConcurrentChanges(t *testing.T) {
	t.Run("transfer other half changed", func(t *testing.T) {
		r := newTxnRun(t, 5, 1, map[string]int{})
		api := r.h.Transactions
		sent, got, more := money.New(10_000, "USD"), money.New(9_000, "EUR"), money.New(9_500, "EUR")
		_, err := api.Add(r.ctx, transactions.Draft{ID: "a", AccountID: "chk", Amount: &sent, CategoryID: "c-food", Payee: "Shop", Day: r.h.Kernel.Today()})
		r.ok(err)
		_, err = api.MakeTransfer(r.ctx, transactions.Pairing{Transaction: r.refs("a")[0], NewID: "b", AccountID: "eur", Received: &got})
		r.ok(err)
		first, second := r.openForm("a"), r.openForm("a")
		second.Received = &more
		_, err = api.Edit(r.ctx, second.Edit)
		r.ok(err)
		before := r.saved()
		first.Note = "hello"
		if _, err = api.Edit(r.ctx, first.Edit); !errors.Is(err, kernel.ErrConflict) {
			t.Errorf("older form saved: err=%v, want ErrConflict", err)
		}
		if diff := differs(before, r.saved()); diff != "" {
			t.Errorf("refused edit wrote changes:\n%s", diff)
		}
		if amt, _, _ := r.txnByID("b"); amt != more {
			t.Errorf("b amount = %v, want %v", amt, more)
		}
	})

	t.Run("event link changed", func(t *testing.T) {
		r := newTxnRun(t, 5, 1, map[string]int{})
		api := r.h.Transactions
		_, err := r.h.Events.Add(r.ctx, events.Draft{ID: "e1", Name: "Trip", FirstDay: r.h.Kernel.Today()})
		r.ok(err)
		five := money.New(500, "USD")
		_, err = api.Add(r.ctx, transactions.Draft{ID: "c", AccountID: "chk", Amount: &five, CategoryID: "c-food", Payee: "Cafe", Day: r.h.Kernel.Today()})
		r.ok(err)
		open := r.openForm("c")
		_, err = r.h.Events.SetTagged(r.ctx, "e1", "c", true)
		r.ok(err)
		before := r.saved()
		open.Note = "x"
		if _, err = api.Edit(r.ctx, open.Edit); !errors.Is(err, kernel.ErrConflict) {
			t.Errorf("older form saved after event link: err=%v, want ErrConflict", err)
		}
		if diff := differs(before, r.saved()); diff != "" {
			t.Errorf("refused edit wrote changes:\n%s", diff)
		}
		if got := r.openForm("c").EventID; got != "e1" {
			t.Errorf("event = %q, want e1", got)
		}
	})

	t.Run("refund link added", func(t *testing.T) {
		r := newTxnRun(t, 5, 1, map[string]int{})
		api := r.h.Transactions
		fifty := money.New(5_000, "USD")
		_, err := api.Add(r.ctx, transactions.Draft{ID: "p", AccountID: "chk", Amount: &fifty, CategoryID: "c-food", Payee: "Store", Day: r.h.Kernel.Today()})
		r.ok(err)
		_, err = api.Add(r.ctx, transactions.Draft{ID: "q", AccountID: "chk", Amount: &fifty, ComesIn: true, CategoryID: "c-food", MoneyBack: true, Payee: "Store", Day: r.h.Kernel.Today()})
		r.ok(err)
		open := r.openForm("q")
		_, err = api.Link(r.ctx, transactions.Link{Transaction: r.refs("q")[0], Kind: transactions.LinkRefund, RecordID: "p"})
		r.ok(err)
		before := r.saved()
		open.ComesIn = false
		if _, err = api.Edit(r.ctx, open.Edit); !errors.Is(err, kernel.ErrConflict) {
			t.Errorf("older form saved after refund link: err=%v, want ErrConflict", err)
		}
		if diff := differs(before, r.saved()); diff != "" {
			t.Errorf("refused edit wrote changes:\n%s", diff)
		}
		if _, _, in := r.txnByID("q"); !in {
			t.Error("q flipped direction despite conflict")
		}
	})

	t.Run("purchase group link added", func(t *testing.T) {
		r := newTxnRun(t, 5, 1, map[string]int{})
		api := r.h.Transactions
		ten := money.New(1_000, "USD")
		for _, id := range []string{"g1", "g2"} {
			_, err := api.Add(r.ctx, transactions.Draft{ID: id, AccountID: "chk", Amount: &ten, CategoryID: "c-food", Payee: "Shop", Day: r.h.Kernel.Today()})
			r.ok(err)
		}
		open := r.openForm("g1")
		_, err := api.Group(r.ctx, "grp", r.refs("g1", "g2"))
		r.ok(err)
		before := r.saved()
		open.Note = "stale"
		if _, err = api.Edit(r.ctx, open.Edit); !errors.Is(err, kernel.ErrConflict) {
			t.Errorf("older form saved after group link: err=%v, want ErrConflict", err)
		}
		if diff := differs(before, r.saved()); diff != "" {
			t.Errorf("refused edit wrote changes:\n%s", diff)
		}
	})

	t.Run("unchanged form and other entries do not conflict and undo redo stay exact", func(t *testing.T) {
		r := newTxnRun(t, 5, 1, map[string]int{})
		api := r.h.Transactions
		_, err := r.h.Events.Add(r.ctx, events.Draft{ID: "e1", Name: "Trip", FirstDay: r.h.Kernel.Today()})
		r.ok(err)
		ten := money.New(1_000, "USD")
		_, err = api.Add(r.ctx, transactions.Draft{ID: "x", AccountID: "chk", Amount: &ten, CategoryID: "c-food", Payee: "Shop X", Day: r.h.Kernel.Today(), EventID: "e1"})
		r.ok(err)
		_, err = api.Add(r.ctx, transactions.Draft{ID: "y", AccountID: "chk", Amount: &ten, CategoryID: "c-food", Payee: "Shop Y", Day: r.h.Kernel.Today()})
		r.ok(err)
		fx, fy := r.openForm("x"), r.openForm("y")
		fy.Note = "changed y"
		_, err = api.Edit(r.ctx, fy.Edit)
		r.ok(err)
		beforeX := r.saved()
		fx.Note = "changed x"
		rec, err := api.Edit(r.ctx, fx.Edit)
		r.ok(err)
		afterX := r.saved()
		undone, err := r.h.Kernel.Undo(r.ctx, rec)
		if err != nil {
			t.Fatalf("undo: %v", err)
		}
		if diff := differs(beforeX, r.saved()); diff != "" {
			t.Fatalf("undo not exact:\n%s", diff)
		}
		if _, err = r.h.Kernel.Undo(r.ctx, undone); err != nil {
			t.Fatalf("redo: %v", err)
		}
		if diff := differs(afterX, r.saved()); diff != "" {
			t.Fatalf("redo not exact:\n%s", diff)
		}
	})
}
