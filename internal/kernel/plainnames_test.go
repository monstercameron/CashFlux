// SPDX-License-Identifier: MIT

package kernel_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// "Food" with a NUL in it was a second category that looked the same on every page.
func TestANewNameIsOnOneLine(t *testing.T) {
	f := kerneltest.New(t)
	old := domain.Task{ID: "old", Title: "Call\nthe bank"}
	kerneltest.Seed(t, f, kernel.Tasks, old)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "a", Name: "Checking", Currency: "USD"})
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.names", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		old.Notes = "today\nor tomorrow"
		for _, err := range []error{
			kernel.Put(tx, kernel.Categories, category("put", "Fo\x00od")),
			kernel.Create(tx, kernel.Categories, category("created", "Eating\r\nout")),
			kernel.Create(tx, kernel.Tasks, domain.Task{ID: "new", Title: "Call \u2028 Ana\x07", Notes: "one\ntwo"}),
			kernel.Put(tx, kernel.Tasks, old),
			kernel.Put(tx, kernel.Recurring, domain.Recurring{ID: "r", Label: "Rent\n", Amount: money.New(-100, "USD")}),
			kernel.Put(tx, kernel.Transactions, domain.Transaction{ID: "t", AccountID: "a", Payee: "Ba\x00ker", Desc: "BAKER\tMAIN ST", Amount: money.New(-100, "USD")}),
			kernel.Put(tx, kernel.Transactions, domain.Transaction{ID: "none", AccountID: "a", Desc: "\x00", Amount: money.New(-100, "USD")}),
		} {
			if err != nil {
				return err
			}
		}
		return nil
	}}); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, c := range kerneltest.All(t, f, kernel.Categories) {
		got[c.ID] = c.Name
	}
	for _, task := range kerneltest.All(t, f, kernel.Tasks) {
		got[task.ID] = task.Title + "|" + task.Notes
	}
	for _, r := range kerneltest.All(t, f, kernel.Recurring) {
		got[r.ID] = r.Label
	}
	for _, p := range kerneltest.All(t, f, kernel.Transactions) {
		got[p.ID] = p.Payee + "|" + p.Desc
	}
	for id, want := range map[string]string{
		"put": "Food", "created": "Eating out", "new": "Call Ana|one\ntwo", "r": "Rent", "t": "Baker|BAKER MAIN ST", "none": "|",
		// What an earlier version saved stays until the person changes it.
		"old": "Call\nthe bank|today\nor tomorrow",
	} {
		if got[id] != want {
			t.Errorf("%s is %q, want %q", id, got[id], want)
		}
	}
}
