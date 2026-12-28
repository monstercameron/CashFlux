// SPDX-License-Identifier: MIT

package kernel_test

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

const paidList, menuList = "cashflux:occurrences:paid", "cashflux:nav-menu:ana"

// doing runs plan in a command.
func doing(t *testing.T, f *kerneltest.Fixture, plan func(*kernel.Tx) error) error {
	t.Helper()
	_, err := f.Do(t.Context(), kernel.Command{Name: "test.saved", Needs: kernel.EditRecords, Plan: plan})
	return err
}

// A page goes on without a value that nobody can read. A command stops at it, unless it only says how something looks.
func TestSavedValues(t *testing.T) {
	count := func(raw string) (n int, err error) {
		if raw == "" {
			return -1, nil
		}
		return n, json.Unmarshal([]byte(raw), &n)
	}
	for text, want := range map[string]struct {
		there  bool
		by     int
		broken bool
	}{
		"5": {true, 5, false}, "": {false, -1, false}, " ": {false, -1, true}, "{": {false, -1, true}, "[1]": {false, -1, true},
	} {
		for _, name := range []string{paidList, menuList} {
			f := kerneltest.New(t)
			f.Unreadable("the test is about it")
			f.Store.Write(t, "appkv", name, text)
			read := func(r kernel.Reader) error {
				n, ok, err := kernel.Saved[int](r, kernel.Values, name)
				by, errBy := kernel.SavedBy(r, kernel.Values, name, count)
				if err == nil && (ok != want.there || ok && n != 5) || errBy == nil && by != want.by {
					t.Errorf("%s = %q: %d, %v and %d", name, text, n, ok, by)
				}
				return errors.Join(err, errBy)
			}
			if _, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (int, error) { return 0, read(r) }); err != nil {
				t.Errorf("%s = %q stops a page: %v", name, text, err)
			}
			if err := doing(t, f, func(tx *kernel.Tx) error { return read(tx) }); (err != nil) != (want.broken && name == paidList) || err != nil && !kernel.IsUnreadable(err) {
				t.Errorf("%s = %q in a command: %v", name, text, err)
			}
		}
	}
}

// Of a value with one part of another type, a page keeps the other parts.
func TestASavedValueKeepsThePartsThatFit(t *testing.T) {
	f := kerneltest.New(t)
	f.Unreadable("the test is about it")
	f.Store.Write(t, "appkv", paidList, `{"a":1,"b":"x"}`)
	got, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (int, error) {
		value, ok, err := kernel.Saved[struct{ A, B int }](r, kernel.Values, paidList)
		if !ok {
			t.Error("nothing is left of it")
		}
		return value.A, err
	})
	if err != nil || got != 1 {
		t.Errorf("got %d, %v", got, err)
	}
}

// A reaction that needs a value nobody can read waits: what it had begun is gone, and what somebody entered is saved. An
// invariant only looks, so it goes on as a page does.
func TestReactionsWaitForAValueThatNobodyCanRead(t *testing.T) {
	needs := func(tx *kernel.Tx) error {
		_, _, err := kernel.Saved[map[string]int](tx, kernel.Values, paidList)
		return err
	}
	looked := 0
	f := kerneltest.New(t, func(c *kernel.Config) {
		tables := []string{kernel.Categories.Table()}
		c.Reactions = []kernel.Hook{{Name: "begins", Tables: tables, Run: func(tx *kernel.Tx) error {
			if err := kernel.Put(tx, kernel.Members, domain.Member{ID: "half", Name: "Half"}); err != nil {
				return err
			}
			return needs(tx)
		}}, {Name: "works", Tables: tables, Run: func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.Members, domain.Member{ID: "whole", Name: "Whole"})
		}}}
		c.Invariants = []kernel.Hook{{Name: "looks", Tables: tables, Run: func(tx *kernel.Tx) error { looked++; return needs(tx) }}}
	})
	f.Unreadable("the test is about it")
	f.Store.Write(t, "appkv", paidList, "{")
	if err := doing(t, f, func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense})
	}); err != nil || looked == 0 {
		t.Fatalf("refused: %v, looked %d times", err, looked)
	}
	members := kerneltest.All(t, f, kernel.Members)
	if len(kerneltest.All(t, f, kernel.Categories)) != 1 || len(members) != 1 || members[0].ID != "whole" {
		t.Errorf("saved %+v", members)
	}
}

func TestUnreadable(t *testing.T) {
	f := kerneltest.New(t)
	f.Unreadable("the test is about it")
	for name, text := range map[string]string{paidList: "{", menuList: "[1", "cashflux:keep": "{}", "cashflux:household:left:ana": "{Ana}", "cashflux:notify:feed": "{"} {
		f.Store.Write(t, "appkv", name, text)
	}
	got, err := kernel.Query(t.Context(), f.Kernel, kernel.Unreadable)
	if slices.Sort(got); err != nil || !slices.Equal(got, []string{menuList, paidList}) {
		t.Errorf("got %q, %v", got, err)
	}
}
