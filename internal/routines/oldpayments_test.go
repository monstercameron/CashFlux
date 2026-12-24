// SPDX-License-Identifier: MIT

package routines_test

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

func (w *window) pays(t *testing.T, id, name, category string) {
	t.Helper()
	ok(t, w.app.PutTransaction(domain.Transaction{ID: id, AccountID: "checking", Date: date(5), Payee: name, Desc: name, Amount: usd(-500),
		CategoryID: category, Reviewed: true, Source: domain.TxnSourceManual}))
}

func (w *window) filed(t *testing.T, id string) string {
	t.Helper()
	rows := w.app.Transactions()
	at := slices.IndexFunc(rows, func(row domain.Transaction) bool { return row.ID == id })
	return rows[at].CategoryID
}

// Old payments wait until everything from other devices is here. Then those that are sure get their category,
// the person hears of it, and after an undo it is not done again.
func TestOldPaymentsGetTheirCategory(t *testing.T) {
	c := newComputer()
	w := c.window(t)
	w.household(t)
	for _, id := range []string{"one", "two", "three"} {
		w.pays(t, id, "Kiosk", "fun")
	}
	w.pays(t, "old", "Kiosk", "")
	w.pays(t, "unknown", "Zebra", "")
	ok(t, w.keeper.Save(t.Context()))
	c.close()

	w = c.window(t)
	w.unsynced = true
	c.pass(5 * time.Minute)
	if got := w.filed(t, "old"); got != "" {
		t.Fatalf("it is filed under %q before everything has come in", got)
	}
	w.unsynced = false
	w.own.Look()
	c.pass(time.Minute)
	if got := []string{w.filed(t, "old"), w.filed(t, "unknown")}; !slices.Equal(got, []string{"fun", ""}) {
		t.Errorf("filed under %q", got)
	}
	want := []string{"Old payments got a category | Filed by CashFlux: 1. Your rules or your earlier choices made that certain. You can undo it in one step in Activity. Still without a category: 1."}
	if got := w.notes(t); !slices.Equal(got, want) {
		t.Errorf("it says %q", got)
	}

	history := w.history(t)
	at := slices.IndexFunc(history, func(e auditlog.Entry) bool { return e.Command == "transactions.fileOld" })
	if _, err := w.host.Kernel.Reverse(t.Context(), history[at].ID, func(*kernel.Tx, kernel.Reversal) error { return nil }); err != nil {
		t.Fatal(err)
	}
	c.sleep(day)
	c.close()
	w = c.window(t)
	c.pass(5 * time.Minute)
	if got := w.filed(t, "old"); got != "" {
		t.Errorf("after an undo it is filed under %q again", got)
	}
}
