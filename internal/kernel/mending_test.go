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

// counter keeps the color of category "sum" at the name of category "a": the smallest thing that has to
// be true of a record that stays when another one goes back to what it was.
func counter(t *testing.T, mends bool) *kerneltest.Fixture {
	f := kerneltest.New(t, func(c *kernel.Config) {
		c.Reactions = []kernel.Hook{{Name: "test.follow", Tables: []string{kernel.Categories.Table()}, Mends: mends, Run: func(tx *kernel.Tx) error {
			if !tx.Undoing() {
				return nil // so that only undos write what nobody asked for
			}
			since, err := tx.Since()
			if err != nil || !since.ChangedAny(kernel.Categories.Table()) {
				return err
			}
			a, _, err := kernel.Get(tx, kernel.Categories, "a")
			if err != nil {
				return err
			}
			sum, err := kernel.Require(tx, kernel.Categories, "sum")
			if err != nil || sum.Color == a.Name {
				return err
			}
			sum.Color = a.Name
			return kernel.Put(tx, kernel.Categories, sum)
		}}}
	})
	kerneltest.Seed(t, f, kernel.Categories, category("a", "one"), domain.Category{ID: "sum", Name: "Sum", Color: "one"})
	return f
}

// colored sets the color and says so in an entry of its own.
func colored(t *testing.T, f *kerneltest.Fixture, color string) kernel.Receipt {
	t.Helper()
	return do(t, f, kernel.Command{Name: "test.color", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		sum, err := kernel.Require(tx, kernel.Categories, "sum")
		if err != nil {
			return err
		}
		sum.Color = color
		return kernel.Put(tx, kernel.Categories, sum)
	}})
}

func sum(t *testing.T, f *kerneltest.Fixture) domain.Category {
	t.Helper()
	for _, c := range kerneltest.All(t, f, kernel.Categories) {
		if c.ID == "sum" {
			return c
		}
	}
	t.Fatal("no sum")
	return domain.Category{}
}

func reverse(t *testing.T, f *kerneltest.Fixture, id string) kernel.Receipt {
	t.Helper()
	receipt, err := f.Reverse(t.Context(), id, yes)
	if err != nil {
		t.Fatal(err)
	}
	return receipt
}

func TestAnUndoMendsWhatStays(t *testing.T) {
	f := counter(t, true)
	named := do(t, f, rename("sum", to("Total")))
	changed := do(t, f, rename("a", to("two")))
	colored(t, f, "two")

	undone := reverse(t, f, changed.EntryID)
	if got := sum(t, f).Color; got != "one" || len(undone.Changes) != 2 {
		t.Fatalf("the color is %q after %d changes", got, len(undone.Changes))
	}
	reverse(t, f, changed.EntryID) // puts it back, with what the undo had mended
	if got := sum(t, f).Color; got != "two" {
		t.Errorf("the color is %q with the change put back", got)
	}
	reverse(t, f, changed.EntryID)

	// What was mended is no change that somebody made, so it is not in the way of an older one.
	back := reversal(t, f, named.EntryID)
	if back.Obstacle != kernel.NoObstacle || len(back.Entries) != 2 { // the name and the color set by hand
		t.Fatalf("undoing the name takes %v, obstacle %q", ids(back.Entries), back.Obstacle)
	}
	reverse(t, f, named.EntryID)
	if got := sum(t, f); got.Name != "Sum" || got.Color != "one" {
		t.Errorf("got %+v", got)
	}
}

func TestPuttingBackKeepsWhatChangedSince(t *testing.T) {
	f := counter(t, true)
	changed := do(t, f, rename("a", to("two")))
	colored(t, f, "two")
	reverse(t, f, changed.EntryID)
	do(t, f, rename("sum", to("Total")))
	reverse(t, f, changed.EntryID)
	if got := sum(t, f); got.Name != "Total" || got.Color != "two" {
		t.Errorf("got %+v, want the new name and a color that was mended again", got)
	}
}

// Undoing what an undo has mended already would write nothing, and the page says so.
func TestNothingLeftToUndo(t *testing.T) {
	f := counter(t, true)
	changed := do(t, f, rename("a", to("two")))
	set := colored(t, f, "two")
	reverse(t, f, changed.EntryID)
	if got := reversal(t, f, set.EntryID); got.Obstacle != kernel.ChangedSince || got.After() != nil {
		t.Errorf("obstacle %q, %d changes", got.Obstacle, len(got.Changes))
	}
}

// The undo mended the color to what it was already, so its entry does not have the record at all, or to
// something else than what it took back would give. Neither is in the way of older changes.
func TestMendedToWhatItWasAlready(t *testing.T) {
	f := counter(t, true)
	named := do(t, f, rename("sum", to("Total")))
	first := do(t, f, rename("a", to("two")))
	colored(t, f, "two")
	both := do(t, f, kernel.Command{Name: "test.both", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return errors.Join(kernel.Put(tx, kernel.Categories, category("a", "three")), kernel.Put(tx, kernel.Categories, domain.Category{ID: "sum", Name: "Total", Color: "one"}))
	}})
	undone := reverse(t, f, first.EntryID)
	if got := sum(t, f).Color; got != "one" || slices.ContainsFunc(undone.Changes, func(c kernel.Change) bool { return c.ID == "sum" }) {
		t.Fatalf("set-up: the color is %q after %+v", got, undone.Changes)
	}
	if got := reversal(t, f, both.EntryID); !got.PutsBack {
		t.Fatal("set-up: the later change was not taken along")
	}
	reverse(t, f, named.EntryID)
	if got := sum(t, f).Name; got != "Sum" {
		t.Errorf("the name is %q", got)
	}
}

func TestOtherReactionsStayOutOfAnUndo(t *testing.T) {
	f := counter(t, false)
	changed := do(t, f, rename("a", to("two")))
	colored(t, f, "two")
	if undone := reverse(t, f, changed.EntryID); len(undone.Changes) != 1 {
		t.Errorf("%d records changed, want 1", len(undone.Changes))
	}
}

func TestLaterChangedFuncMatchesTableAndID(t *testing.T) {
	var matched, missed bool
	f := kerneltest.New(t, func(c *kernel.Config) {
		c.Reactions = []kernel.Hook{{Name: "test.match", Tables: []string{kernel.Categories.Table()}, Mends: true, Run: func(tx *kernel.Tx) error {
			if !tx.Undoing() {
				return nil
			}
			since, err := tx.Since()
			if err != nil {
				return err
			}
			matched = since.ChangedFunc(kernel.Categories.Table(), func(id string) bool { return id == "b" })
			missed = since.ChangedFunc(kernel.Categories.Table(), func(id string) bool { return id == "c" })
			return nil
		}}}
	})
	kerneltest.Seed(t, f, kernel.Categories, category("a", "one"), category("b", "two"))
	first := do(t, f, rename("a", to("alpha")))
	do(t, f, rename("b", to("beta")))
	reverse(t, f, first.EntryID)
	if !matched || missed {
		t.Fatalf("ChangedFunc: matched=%v missed=%v, want true/false", matched, missed)
	}
}
