// SPDX-License-Identifier: MIT

package kernel_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func TestNamesAreThoseThatAreSet(t *testing.T) {
	f := kerneltest.New(t)
	f.Store.Write(t, "appkv", "b", "1")
	f.Store.Write(t, "appkv", "a", "1")
	f.Store.Write(t, "appkv", "a:more", "1")
	f.Store.Write(t, "settingskv", "a", "of the other space")
	names := func(r kernel.Reader, space kernel.Keyspace, want ...string) {
		t.Helper()
		if got, err := kernel.Names(r, space); err != nil || !slices.Equal(got, want) {
			t.Errorf("names = %q, %v, want %q", got, err, want)
		}
	}
	receipt, err := f.Do(t.Context(), kernel.Command{Name: "test.names", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		names(tx, kernel.Values, "a", "a:more", "b")
		if err := errors.Join(kernel.ClearValue(tx, kernel.Values, "a"), kernel.SetValue(tx, kernel.Values, "c", "1"),
			kernel.SetValue(tx, kernel.Values, "b", "2"), kernel.SetValue(tx, kernel.Values, "d", ""), kernel.ClearValue(tx, kernel.Values, "d")); err != nil {
			return err
		}
		names(tx, kernel.Values, "a:more", "b", "c")
		names(tx, kernel.SettingValues, "a")
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	if _, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (int, error) {
		names(r, kernel.Values, "a", "a:more", "b")
		return 0, nil
	}); err != nil {
		t.Fatal(err)
	}
}

// Putting a household in place is nothing that happened in it: reactions stay out, and do not catch up
// with it at the next command. Everything else holds as for any command.
func TestAWholeHouseholdKeepsReactionsOut(t *testing.T) {
	var seen []string
	refused := errors.New("no such category")
	f := kerneltest.New(t, func(cfg *kernel.Config) {
		cfg.Reactions = []kernel.Hook{{Name: "test.count", Tables: []string{"categories"}, Run: func(tx *kernel.Tx) error {
			deltas, err := kernel.Deltas(tx, kernel.Categories)
			for _, delta := range deltas {
				seen = append(seen, delta.ID)
			}
			return err
		}}}
		cfg.Invariants = []kernel.Hook{{Name: "test.refuse", Tables: []string{"categories"}, Run: func(tx *kernel.Tx) error {
			if _, found, err := kernel.Get(tx, kernel.Categories, "never"); err != nil || !found {
				return err
			}
			return refused
		}}}
	})
	whole := func(records ...domain.Category) kernel.Command {
		cmd := put("test.whole", records...)
		cmd.Whole = true
		return cmd
	}
	receipt, err := f.Do(t.Context(), whole(category("food", "Food"), category("rent", "Rent")))
	if err != nil || len(receipt.Changes) != 2 || receipt.EntryID == "" || !receipt.Whole || len(seen) != 0 {
		t.Fatalf("receipt = %+v, %v, reactions saw %q", receipt, err, seen)
	}
	if _, err := f.Do(t.Context(), put("test.add", category("fun", "Fun"))); err != nil || !slices.Equal(seen, []string{"fun"}) {
		t.Errorf("the next command: %v, reactions saw %q", err, seen)
	}
	if _, err := f.Do(t.Context(), whole(category("never", "Never"))); !errors.Is(err, refused) {
		t.Errorf("invariants were left out: %v", err)
	}
	if back, err := f.Undo(t.Context(), receipt); err != nil || !back.Whole || len(kerneltest.All(t, f, kernel.Categories)) != 1 {
		t.Errorf("undo: %+v, %v", back, err)
	}
	f.Identity.Become(domain.RoleViewer)
	if _, err := f.Do(t.Context(), whole(category("food", "Food"))); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("a viewer: %v", err)
	}
}
