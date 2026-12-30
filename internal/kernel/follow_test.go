// SPDX-License-Identifier: MIT

package kernel_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// TestWhatAReactionAddsIsFollowedOnce fails when the reactions before one do not see what it adds, or see the rest of
// the command again.
func TestWhatAReactionAddsIsFollowedOnce(t *testing.T) {
	table := []string{kernel.Categories.Table()}
	var seen [][]string
	watch := kernel.Hook{Name: "watch", Tables: table, Run: func(tx *kernel.Tx) error {
		deltas, err := kernel.Deltas(tx, kernel.Categories)
		var turn []string
		for _, d := range deltas {
			was, is := "", ""
			if d.Before != nil {
				was = d.Before.Name
			}
			if d.After != nil {
				is = d.After.Name
			}
			turn = append(turn, d.ID+": "+was+" to "+is)
		}
		seen = append(seen, turn)
		return err
	}}
	idle := kernel.Hook{Name: "idle", Tables: []string{kernel.Goals.Table()}, Run: func(*kernel.Tx) error { return errors.New("it was asked for nothing") }}
	var add func(tx *kernel.Tx) error
	f := kerneltest.New(t, func(c *kernel.Config) {
		c.Reactions = []kernel.Hook{watch, idle, {Name: "add", Tables: table, Run: func(tx *kernel.Tx) error {
			if err := tx.Follow(func() error { return add(tx) }, []kernel.Hook{watch, idle}); err != nil {
				return err
			}
			deltas, err := kernel.Deltas(tx, kernel.Categories)
			if len(deltas) != 3 {
				t.Errorf("afterwards the whole command counts again, got %+v", deltas)
			}
			return err
		}}}
	})
	add = func(tx *kernel.Tx) error {
		return errors.Join(kernel.Put(tx, kernel.Categories, category("b", "B+")), kernel.Put(tx, kernel.Categories, category("c", "C")))
	}
	if _, err := f.Do(t.Context(), put("test.put", category("a", "A"), category("b", "B"))); err != nil {
		t.Fatal(err)
	}
	if want := [][]string{{"a:  to A", "b:  to B"}, {"b: B to B+", "c:  to C"}}; !reflect.DeepEqual(seen, want) {
		t.Errorf("got  %q\nwant %q", seen, want)
	}

	odd := errors.New("odd")
	for name, fails := range map[string]func(tx *kernel.Tx) error{
		"the work": func(*kernel.Tx) error { return odd },
		"what follows": func(tx *kernel.Tx) error {
			return tx.Follow(func() error { return kernel.Put(tx, kernel.Categories, category("e", "E")) }, []kernel.Hook{{Name: "no", Tables: table, Run: func(*kernel.Tx) error { return odd }}})
		},
	} {
		add = fails
		if _, err := f.Do(t.Context(), put("test.put", category("d", "D"))); !errors.Is(err, odd) || len(names(t, f)) != 3 {
			t.Errorf("%s fails: %v, and %v is there", name, err, names(t, f))
		}
	}
	add = func(tx *kernel.Tx) error { return kernel.Put(tx, kernel.Categories, category("e", "E")) }
	again := kernel.Hook{Name: "again", Tables: table, Run: func(tx *kernel.Tx) error { return tx.Follow(func() error { return nil }, nil) }}
	g := kerneltest.New(t, func(c *kernel.Config) {
		c.Reactions = []kernel.Hook{{Name: "add", Tables: table, Run: func(tx *kernel.Tx) error {
			return tx.Follow(func() error { return add(tx) }, []kernel.Hook{again})
		}}}
	})
	if _, err := g.Do(t.Context(), put("test.put", category("d", "D"))); !errors.Is(err, kernel.ErrInternal) {
		t.Errorf("following without an end: %v", err)
	}
}
