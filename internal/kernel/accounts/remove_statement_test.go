// SPDX-License-Identifier: MIT

package accounts_test

import (
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

// The statement that somebody had begun to match stayed in storage when its account was deleted. It goes with the
// account now, and comes back with it, also from Activity and also when that is itself taken back.
func TestTheKeptStatementGoesWithItsAccount(t *testing.T) {
	begin := func(t *testing.T) (*kerneltest.Fixture, func() string, func(map[string]map[string]string) map[string]map[string]string) {
		f, api := household(t)
		if _, err := api.KeepStatement(t.Context(), "spare", statement(12_00, 5)); err != nil {
			t.Fatal(err)
		}
		kept := func() string { return f.Store.Dump()["appkv"][reconcile.DraftKey("spare")] }
		if kept() == "" {
			t.Fatal("there is no statement")
		}
		books := func(all map[string]map[string]string) map[string]map[string]string {
			delete(all, kernel.History.Table())
			return all
		}
		return f, kept, books
	}
	newest := func(t *testing.T, f *kerneltest.Fixture) auditlog.Entry {
		t.Helper()
		all := kerneltest.All(t, f, kernel.History)
		auditlog.Sort(all)
		return all[0]
	}
	remove := func(t *testing.T, f *kerneltest.Fixture) kernel.Receipt {
		t.Helper()
		receipt, err := accounts.New(f.Kernel).Remove(t.Context(), "spare")
		if err != nil {
			t.Fatal(err)
		}
		return receipt
	}

	t.Run("Undo in the message", func(t *testing.T) {
		f, kept, _ := begin(t)
		before := f.Store.Dump()
		receipt := remove(t, f)
		if kept() != "" {
			t.Errorf("the statement is still there: %s", kept())
		}
		if _, err := f.Undo(t.Context(), receipt); err != nil || !reflect.DeepEqual(before, f.Store.Dump()) {
			t.Errorf("Undo does not restore everything: %v", err)
		}
	})
	t.Run("Undo and Redo in Activity", func(t *testing.T) {
		f, kept, books := begin(t)
		before := books(f.Store.Dump())
		remove(t, f)
		without := books(f.Store.Dump())
		deleted := newest(t, f)
		if deleted.EntityType != "account" || deleted.Summary != "Spare" {
			t.Errorf("the entry is about the %s %q", deleted.EntityType, deleted.Summary)
		}
		f.Clock.Set(f.Clock.Now().Add(1))
		if _, err := f.Kernel.Reverse(t.Context(), deleted.ID, func(*kernel.Tx, kernel.Reversal) error { return nil }); err != nil {
			t.Fatal(err)
		}
		if got := books(f.Store.Dump()); !reflect.DeepEqual(before, got) {
			t.Errorf("there was\n%v\nand is\n%v", before, got)
		}
		// Somebody goes on with the statement, which is in no entry, and then the account goes again.
		if _, err := accounts.New(f.Kernel).KeepStatement(t.Context(), "spare", statement(99_00, 6)); err != nil {
			t.Fatal(err)
		}
		later := kept()
		f.Clock.Set(f.Clock.Now().Add(1))
		back := newest(t, f)
		if _, err := f.Kernel.Reverse(t.Context(), back.ID, func(*kernel.Tx, kernel.Reversal) error { return nil }); err != nil {
			t.Fatal(err)
		}
		if got := books(f.Store.Dump()); !reflect.DeepEqual(without, got) {
			t.Errorf("without the account there was\n%v\nand is\n%v", without, got)
		}
		f.Clock.Set(f.Clock.Now().Add(1))
		if _, err := f.Kernel.Reverse(t.Context(), newest(t, f).ID, func(*kernel.Tx, kernel.Reversal) error { return nil }); err != nil {
			t.Fatal(err)
		}
		if kept() != later {
			t.Errorf("the statement is %q, want %q", kept(), later)
		}
	})
	t.Run("working on a statement is in no history", func(t *testing.T) {
		f, _, _ := begin(t)
		if all := kerneltest.All(t, f, kernel.History); len(all) > 0 {
			t.Errorf("the history has %+v", all)
		}
	})
}
