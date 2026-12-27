// SPDX-License-Identifier: MIT

package kernel_test

import (
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// oneName says that no two categories have the same name.
func oneName(r kernel.Reader, touched kernel.Touched) ([]kernel.Breach, error) {
	all, err := kernel.List(r, kernel.Categories)
	var out []kernel.Breach
	for _, id := range touched.IDs(kernel.Categories.Table()) {
		for _, c := range all {
			if at := indexOf(all, id); at >= 0 && c.ID != id && all[at].Name == c.Name {
				out = append(out, kernel.Breach{
					Problem: kernel.Problem{Code: "test.same", Args: []any{c.Name}},
					Records: []kernel.RecordRef{kernel.RefOf(kernel.Categories, id), kernel.RefOf(kernel.Categories, c.ID)},
				})
			}
		}
	}
	return out, err
}

func indexOf(all []domain.Category, id string) int {
	for i, c := range all {
		if c.ID == id {
			return i
		}
	}
	return -1
}

func keeper(t *testing.T, make func(string, []string, ...func(kernel.Reader, kernel.Touched) ([]kernel.Breach, error)) kernel.Hook) *kerneltest.Fixture {
	return kerneltest.New(t, func(c *kernel.Config) {
		c.Invariants = []kernel.Hook{make("test.names", []string{kernel.Categories.Table()}, oneName)}
	})
}

func to(name string) func(string) string { return func(string) string { return name } }

func broken(err error) bool {
	return problem(err) == "test.same" && !errors.Is(err, kernel.ErrConflict) // a form would try a conflict again and again
}

func TestARuleIsKeptWhoeverWrites(t *testing.T) {
	f := keeper(t, kernel.Keep)
	kerneltest.Seed(t, f, kernel.Categories, category("a", "Food"), category("b", "Fun"))
	if _, err := f.Do(t.Context(), rename("b", to("Food"))); !broken(err) {
		t.Errorf("a command broke the rule: %v", err)
	}
	freed := do(t, f, rename("a", to("Groceries")))
	taken := do(t, f, rename("b", to("Food")))
	back := reversal(t, f, freed.EntryID)
	if err := kernelRefusal(t, f, freed.EntryID); !broken(err) {
		t.Errorf("the preview of %+v says %v", back.Entries, err)
	}
	if _, err := f.Reverse(t.Context(), freed.EntryID, yes); !broken(err) {
		t.Errorf("an undo broke the rule: %v", err)
	}
	if _, err := f.Undo(t.Context(), freed); !broken(err) {
		t.Errorf("an undo from the message broke the rule: %v", err)
	}
	if _, err := f.Reverse(t.Context(), taken.EntryID, yes); err != nil {
		t.Errorf("the later change can't be undone: %v", err)
	}
	if _, err := f.Reverse(t.Context(), freed.EntryID, yes); err != nil {
		t.Errorf("nothing stands in the way any more: %v", err)
	}
}

func kernelRefusal(t *testing.T, f *kerneltest.Fixture, id string) error {
	t.Helper()
	_, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (struct{}, error) {
		back, err := kernel.ReversalOf(r, f.Now(), id)
		if err != nil {
			t.Fatal(err)
		}
		return struct{}{}, f.Refusal(back)
	})
	return err
}

// Books that broke the rule before it was kept open, and stay as usable as others.
func TestBooksThatBreakARuleStayUsable(t *testing.T) {
	f := keeper(t, kernel.Keep)
	kerneltest.Seed(t, f, kernel.Categories, category("a", "Food"), category("b", "Food"), category("c", "Fun"))
	do(t, f, kernel.Command{Name: "test.color", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		c, err := kernel.Require(tx, kernel.Categories, "a")
		c.Color = "#123456"
		return errors.Join(err, kernel.Put(tx, kernel.Categories, c))
	}})
	if _, err := f.Do(t.Context(), rename("c", to("Food"))); !broken(err) {
		t.Errorf("a third one was let in: %v", err)
	}
	mended := do(t, f, rename("a", to("Groceries")))
	if _, err := f.Reverse(t.Context(), mended.EntryID, yes); err != nil {
		t.Errorf("the undo right after a repair is refused: %v", err)
	}
}

// Anything else that changed one of the two since is a reason to refuse what stood there before.
func TestOnlyWhatStoodTogetherComesBack(t *testing.T) {
	f := keeper(t, kernel.Keep)
	kerneltest.Seed(t, f, kernel.Categories, category("a", "Food"), category("b", "Food"), category("c", "Fun"))
	mended := do(t, f, rename("a", to("Groceries")))
	do(t, f, rename("c", to("Games"))) // nothing to do with it
	other := do(t, f, rename("b", to("Eating")))
	if _, err := f.Reverse(t.Context(), other.EntryID, yes); err != nil { // "Food" again, as when a was
		t.Fatal(err)
	}
	if _, err := f.Reverse(t.Context(), mended.EntryID, yes); err != nil {
		t.Errorf("what was undone still counts as a change: %v", err)
	}
	mended = do(t, f, rename("a", to("Groceries")))
	do(t, f, rename("b", to("Eating")))
	do(t, f, rename("b", to("Food")))
	if _, err := f.Reverse(t.Context(), mended.EntryID, yes); !broken(err) {
		t.Errorf("a category that was named again since shares its name: %v", err)
	}
}

func TestARuleForUndoOnly(t *testing.T) {
	f := keeper(t, kernel.KeepOnUndo)
	kerneltest.Seed(t, f, kernel.Categories, category("a", "Food"), category("b", "Fun"))
	freed := do(t, f, rename("a", to("Groceries")))
	do(t, f, rename("b", to("Food")))
	if _, err := f.Reverse(t.Context(), freed.EntryID, yes); !broken(err) {
		t.Errorf("an undo broke the rule: %v", err)
	}
	do(t, f, rename("a", to("Food"))) // a command may
}
