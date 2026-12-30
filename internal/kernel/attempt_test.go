// SPDX-License-Identifier: MIT

package kernel_test

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

var categoryTable = []string{kernel.Categories.Table()}

// noting returns a reaction that keeps the names it was shown, one list for each time that it ran.
func noting(seen *[][]string) kernel.Hook {
	return kernel.Hook{Name: "watch", Tables: categoryTable, Run: func(tx *kernel.Tx) error {
		deltas, err := kernel.Deltas(tx, kernel.Categories)
		var turn []string
		for _, d := range deltas {
			if d.After != nil {
				turn = append(turn, d.After.Name)
			}
		}
		*seen = append(*seen, turn)
		return err
	}}
}

func store(tx *kernel.Tx, categories ...domain.Category) error {
	for _, c := range categories {
		if err := kernel.Put(tx, kernel.Categories, c); err != nil {
			return err
		}
	}
	return nil
}

func plan(f func(tx *kernel.Tx) error) kernel.Command {
	return kernel.Command{Name: "test.plan", Needs: kernel.EditOwn, Plan: f}
}

// What a command settles is followed at once, and only the rest of it when it ends. It is still one change.
func TestSettledWorkIsFollowedOnce(t *testing.T) {
	var seen [][]string
	checked := 0
	f := kerneltest.New(t, func(c *kernel.Config) {
		c.Reactions = []kernel.Hook{noting(&seen)}
		c.Invariants = []kernel.Hook{{Name: "all", Tables: categoryTable, Run: func(tx *kernel.Tx) error {
			deltas, err := kernel.Deltas(tx, kernel.Categories)
			checked = len(deltas)
			return err
		}}}
	})
	receipt, err := f.Do(t.Context(), plan(func(tx *kernel.Tx) error {
		if err := errors.Join(store(tx, category("a", "A"), category("b", "B")), tx.Settle(), tx.Settle()); err != nil {
			return err
		}
		return store(tx, category("b", "B+"), category("c", "C"))
	}))
	if err != nil {
		t.Fatal(err)
	}
	if want := [][]string{{"A", "B"}, {"B+", "C"}}; !reflect.DeepEqual(seen, want) {
		t.Errorf("got  %q\nwant %q", seen, want)
	}
	if checked != 3 || len(receipt.Changes) != 3 {
		t.Errorf("the check saw %d of 3 changes, and the receipt has %d", checked, len(receipt.Changes))
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil || len(names(t, f)) != 0 {
		t.Errorf("one Undo leaves %v: %v", names(t, f), err)
	}
}

// Inside the work of a Follow the reactions of that Follow come, and the household's do not run a second time.
func TestSettlingInsideAFollow(t *testing.T) {
	var seen [][]string
	watch := noting(&seen)
	f := kerneltest.New(t, func(c *kernel.Config) {
		c.Reactions = []kernel.Hook{watch, {Name: "add", Tables: categoryTable, Run: func(tx *kernel.Tx) error {
			return tx.Follow(func() error {
				return errors.Join(store(tx, category("b", "B")), tx.Settle(), store(tx, category("c", "C")))
			}, []kernel.Hook{watch})
		}}}
	})
	if _, err := f.Do(t.Context(), put("test.put", category("a", "A"))); err != nil {
		t.Fatal(err)
	}
	if want := [][]string{{"A"}, {"B"}, {"C"}}; !reflect.DeepEqual(seen, want) {
		t.Errorf("got  %q\nwant %q", seen, want)
	}
}

// Reactions and invariants look at a command and are no part of its steps.
func TestAReactionSettlesNothing(t *testing.T) {
	settles := kernel.Hook{Name: "settles", Tables: categoryTable, Run: (*kernel.Tx).Settle}
	for name, change := range map[string]func(*kernel.Config){
		"a reaction":   func(c *kernel.Config) { c.Reactions = []kernel.Hook{settles} },
		"an invariant": func(c *kernel.Config) { c.Invariants = []kernel.Hook{settles} },
		"what follows it": func(c *kernel.Config) {
			c.Reactions = []kernel.Hook{{Name: "add", Tables: categoryTable, Run: func(tx *kernel.Tx) error {
				return tx.Follow(func() error { return store(tx, category("z", "Z")) }, []kernel.Hook{settles})
			}}}
		},
	} {
		f := kerneltest.New(t, change)
		if _, err := f.Do(t.Context(), put("test.put", category("a", "A"))); !errors.Is(err, kernel.ErrInternal) || len(names(t, f)) != 0 {
			t.Errorf("%s settles: %v, and %v is there", name, err, names(t, f))
		}
	}
	odd := errors.New("odd")
	f := kerneltest.New(t, func(c *kernel.Config) {
		c.Reactions = []kernel.Hook{{Name: "odd", Tables: categoryTable, Run: func(*kernel.Tx) error { return odd }}}
	})
	if _, err := f.Do(t.Context(), plan(func(tx *kernel.Tx) error { return errors.Join(store(tx, category("a", "A")), tx.Settle()) })); !errors.Is(err, odd) {
		t.Errorf("a reaction fails: %v", err)
	}
}

// An attempt that is not kept leaves nothing: no record, no earlier value of one, no notice, and nothing to follow.
func TestAnAttemptThatIsNotKept(t *testing.T) {
	var seen [][]string
	f := kerneltest.New(t, func(c *kernel.Config) { c.Reactions = []kernel.Hook{noting(&seen)} })
	try := func(tx *kernel.Tx, keep bool, name string) error {
		return tx.Attempt(func() (bool, error) {
			tx.Notify("test." + name)
			return keep, errors.Join(store(tx, category("a", "A of "+name), category(name, name)), tx.Settle(), store(tx, category("a", "last A of "+name)))
		})
	}
	receipt, err := f.Do(t.Context(), plan(func(tx *kernel.Tx) error {
		if err := errors.Join(store(tx, category("a", "A")), try(tx, false, "given up"), try(tx, true, "kept")); err != nil {
			return err
		}
		return tx.Attempt(func() (bool, error) {
			return false, errors.Join(try(tx, true, "inner"), store(tx, category("kept", "lost")))
		})
	}))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := names(t, f), map[string]string{"a": "last A of kept", "kept": "kept"}; !maps.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if len(receipt.Notices) != 1 || receipt.Notices[0].Code != "test.kept" || len(receipt.Changes) != 2 {
		t.Errorf("got notices %+v and %d changes", receipt.Notices, len(receipt.Changes))
	}
	if last := seen[len(seen)-1]; !slices.Equal(last, []string{"last A of kept"}) {
		t.Errorf("at the end only the rest is followed, got %q of %q", last, seen)
	}

	odd := errors.New("odd")
	_, err = f.Do(t.Context(), plan(func(tx *kernel.Tx) error {
		return tx.Attempt(func() (bool, error) { return false, errors.Join(store(tx, category("x", "X")), odd) })
	}))
	if !errors.Is(err, odd) || len(names(t, f)) != 2 {
		t.Errorf("an error gives up the command: %v, %v", err, names(t, f))
	}
}

// A rehearsal sees what it does, with all that follows, and changes nothing, in a query and inside a command.
func TestARehearsalChangesNothing(t *testing.T) {
	var seen [][]string
	f := kerneltest.New(t, func(c *kernel.Config) { c.Reactions = []kernel.Hook{noting(&seen)} })
	if _, err := f.Do(t.Context(), put("test.put", category("a", "A"))); err != nil {
		t.Fatal(err)
	}
	before, version := f.Store.Dump(), len(seen)
	rehearse := func(r kernel.Reader) error {
		return kernel.Rehearse(r, f.Clock.Now(), func(tx *kernel.Tx) error {
			if err := errors.Join(store(tx, category("b", "B")), tx.Settle()); err != nil {
				return err
			}
			if there, err := kernel.List(tx, kernel.Categories); err != nil || len(there) != 2 {
				t.Errorf("it sees %d records: %v", len(there), err)
			}
			return nil
		})
	}
	if _, err := kernel.Query(context.Background(), f.Kernel, func(r kernel.Reader) (int, error) { return 0, rehearse(r) }); err != nil {
		t.Error(err)
	}
	receipt, err := f.Do(t.Context(), plan(func(tx *kernel.Tx) error { return rehearse(tx) }))
	if err != nil || receipt.Changed() {
		t.Errorf("inside a command it changed %+v: %v", receipt.Changes, err)
	}
	if len(seen) != version+2 || !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Errorf("reactions ran %d times, and the books are %v", len(seen)-version, f.Store.Dump())
	}
	if err := kernel.Rehearse(nil, f.Clock.Now(), func(*kernel.Tx) error { return nil }); !errors.Is(err, kernel.ErrInternal) {
		t.Errorf("on nothing: %v", err)
	}
}
