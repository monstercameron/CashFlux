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
var oneName = kernel.Twins(kernel.Categories, sameName, func(a, _ domain.Category) kernel.Problem {
	return kernel.Problem{Code: "test.same", Args: []any{a.Name}}
})

func sameName(a, b domain.Category) bool { return a.Name == b.Name }

func TestAFormFindsTheTwinOfARecord(t *testing.T) {
	all := []domain.Category{category("a", "Food"), category("b", "Fun"), category("c", "Food")}
	for id, want := range map[string]string{"a": "c", "c": "a", "b": "", "new": ""} {
		one := category(id, "Food")
		if id == "b" || id == "new" {
			one.Name = "Fun " + id
		}
		if twin, ok := kernel.Twin(kernel.Categories, domain.Category{}, one, all, sameName); twin.ID != want || ok != (want != "") {
			t.Errorf("the twin of %s is %q, not %q", id, twin.ID, want)
		}
	}
}

// Two are the same since an earlier version. Everything else about them can change, also into what a third one has not.
func TestAFormLeavesAnOldTwinAlone(t *testing.T) {
	alike := func(a, b domain.Category) bool { return a.Color == b.Color }
	record := func(id, name, color string) domain.Category { return domain.Category{ID: id, Name: name, Color: color} }
	all := []domain.Category{record("a", "Food", "red"), record("b", "Fun", "red"), record("c", "Car", "blue")}
	if twin, ok := kernel.Twin(kernel.Categories, all[0], record("a", "Meals", "red"), all, alike); ok {
		t.Errorf("a new name is refused because of %s, which was the same before", twin.ID)
	}
	if twin, ok := kernel.Twin(kernel.Categories, all[0], record("a", "Food", "blue"), all, alike); !ok || twin.ID != "c" {
		t.Errorf("it became the same as a third one, and the form says %q", twin.ID)
	}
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
	if err := refusal(t, f, freed.EntryID); !broken(err) {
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

func refusal(t *testing.T, f *kerneltest.Fixture, id string) error {
	t.Helper()
	_, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (struct{}, error) {
		back, err := kernel.ReversalOf(r, f.Now(), id)
		if err != nil {
			t.Fatal(err)
		}
		return struct{}{}, f.Settle(back)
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

// "Left" and "Right" belong together. The rule names only the one that is alone, so nothing touched its record when
// the other one goes, and still they never stood like that before.
func TestOnlyWhatStoodBeforeComesBack(t *testing.T) {
	pair := func(r kernel.Reader, _ kernel.Touched) ([]kernel.Breach, error) {
		all, err := kernel.ByID(r, kernel.Categories)
		if _, left := all["left"]; err != nil || !left {
			return nil, err
		}
		if _, right := all["right"]; right {
			return nil, nil
		}
		return []kernel.Breach{{Problem: kernel.Problem{Code: "test.same"}, Records: []kernel.RecordRef{kernel.RefOf(kernel.Categories, "left")}}}, nil
	}
	remove := func(id string) kernel.Command {
		return kernel.Command{Name: "test.remove", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			_, err := kernel.Delete(tx, kernel.Categories, id)
			return err
		}}
	}
	for _, alone := range []bool{false, true} {
		f := kerneltest.New(t, func(c *kernel.Config) {
			c.Invariants = []kernel.Hook{kernel.Keep("test.pair", []string{kernel.Categories.Table()}, pair)}
		})
		kerneltest.Seed(t, f, kernel.Categories, category("right", "Right"), category("c", "Fun"), category("left", "Left"))
		if alone { // books of an earlier version, which an import put in place
			do(t, f, kernel.Command{Name: "test.old", Needs: kernel.EditRecords, Whole: true, Plan: remove("right").Plan})
		}
		gone := do(t, f, remove("left"))
		do(t, f, rename("c", to("Games")))
		if !alone {
			do(t, f, remove("right"))
		}
		if err := refusal(t, f, gone.EntryID); broken(err) == alone {
			t.Errorf("alone before %v: %v", alone, err)
		}
		// A rule that only the page asks is decided in the same way.
		_, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (struct{}, error) {
			back, err := kernel.ReversalOf(r, f.Now(), gone.EntryID)
			return struct{}{}, errors.Join(err, back.Keep(pair))
		})
		if (err == nil) != alone || (kernel.Reversal{}).Keep(pair) != nil {
			t.Errorf("alone before %v, asked by the page: %v", alone, err)
		}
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

// What a rule can ask about an Undo: which records it writes and brings back, and how they were.
func TestARuleSeesWhatAnUndoDoes(t *testing.T) {
	type seen struct {
		undoing, writes, restores, touched bool
		before, earlier                    string
		known                              bool
	}
	var saw map[string]seen
	f := kerneltest.New(t, func(c *kernel.Config) {
		look := func(tx *kernel.Tx) error {
			saw = make(map[string]seen)
			for _, id := range []string{"a", "b", "c"} {
				ref := kernel.RefOf(kernel.Categories, id)
				earlier, known, err := kernel.Earlier(tx, kernel.Categories, id)
				if err != nil {
					return err
				}
				before, _, err := kernel.Get(tx.Before(), kernel.Categories, id)
				if err != nil {
					return err
				}
				saw[id] = seen{tx.Undoing(), tx.Writes(ref), tx.Restores(ref), false, before.Name, earlier.Name, known}
			}
			return nil
		}
		c.Invariants = []kernel.Hook{
			{Name: "test.look", Tables: []string{kernel.Categories.Table()}, Run: look},
			kernel.Keep("test.touched", []string{kernel.Categories.Table()}, func(_ kernel.Reader, touched kernel.Touched) ([]kernel.Breach, error) {
				for _, id := range touched.IDs(kernel.Categories.Table()) {
					s := saw[id]
					s.touched = touched.Any(kernel.Accounts.Table(), kernel.Categories.Table()) && !touched.Any(kernel.Accounts.Table())
					saw[id] = s
				}
				return nil, nil
			}),
		}
	})
	kerneltest.Seed(t, f, kernel.Categories, category("a", "Food"), category("b", "Fun"), category("c", "Gifts"))
	gone := do(t, f, kernel.Command{Name: "test.both", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		_, err := kernel.Delete(tx, kernel.Categories, "a")
		return errors.Join(err, kernel.Put(tx, kernel.Categories, category("b", "Games")))
	}})
	if want := (seen{writes: true, touched: true, before: "Food"}); saw["a"] != want {
		t.Errorf("a command is seen as %+v, want %+v", saw["a"], want)
	}
	do(t, f, rename("c", to("Presents")))
	if _, err := f.Reverse(t.Context(), gone.EntryID, yes); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]seen{
		"a": {undoing: true, writes: true, restores: true, touched: true, earlier: "Food", known: true},
		"b": {undoing: true, writes: true, touched: true, before: "Games", earlier: "Fun", known: true},
		"c": {undoing: true, before: "Presents", earlier: "Gifts", known: true},
	} {
		if saw[id] != want {
			t.Errorf("%s: %+v, want %+v", id, saw[id], want)
		}
	}
}
