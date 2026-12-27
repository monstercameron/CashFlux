// SPDX-License-Identifier: MIT

package duplicates_test

import (
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/dedupe"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
)

// keptAsFound checks what is kept against a new search, twice, and returns the groups.
func keptAsFound(t *testing.T, f *kerneltest.Fixture, when string) []dedupe.Copies {
	t.Helper()
	var want []dedupe.Copies
	for range 2 {
		got, calls, err := kernel.CheckCachedDeps(t.Context(), f.Kernel, func(r kernel.Reader) ([]dedupe.Copies, error) {
			var err error
			if want, err = kernelread.Copies(r); err != nil {
				return nil, err
			}
			return kernelread.KeptCopies(r)
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(calls) == 0 {
			t.Fatalf("%s: nothing was asked of the cache", when)
		}
		seenCopies := false
		for _, call := range calls {
			if call.Name == "kernelread.copies" {
				seenCopies = true
			}
			if len(call.Missing) > 0 {
				t.Errorf("%s: %s reads %v without saying so", when, call.Name, call.Missing)
			}
		}
		if !seenCopies {
			t.Fatalf("%s: kernelread.copies was not checked: %+v", when, calls)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: kept are %d groups, found %d, or they differ", when, len(got), len(want))
		}
		// What one query does to its answer is nothing to the next one.
		for i := range got {
			got[i].Entries[0].From.ID, got[i].Likely = "", !got[i].Likely
			if to := got[i].Entries[0].To; to != nil {
				to.ID = ""
			}
		}
	}
	return want
}

func TestKeptCopiesAreTheFoundOnes(t *testing.T) {
	f, api := decade(t)
	before := keptAsFound(t, f, "at first")
	if len(before) < 100 {
		t.Fatalf("only %d groups", len(before))
	}
	kerneltest.Seed(t, f, kernel.Transactions, typed("new-1", 9), filed("new-2", 9))
	if got := keptAsFound(t, f, "after an import"); len(got) != len(before)+1 {
		t.Errorf("%d groups after an import, want %d", len(got), len(before)+1)
	}
	page, err := api.Page(t.Context(), duplicates.View{})
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := api.KeepApart(t.Context(), page.Likely[0].Entries)
	if err != nil {
		t.Fatal(err)
	}
	apart := func(all []dedupe.Copies) (n int) {
		for _, c := range all {
			if c.Apart {
				n++
			}
		}
		return n
	}
	if got := apart(keptAsFound(t, f, "after a decision")); got != 1 {
		t.Errorf("%d groups are settled, want 1", got)
	}
	f.Identity.Become(domain.RoleViewer)
	keptAsFound(t, f, "for another member")
	f.Identity.Become(domain.RoleOwner)
	if _, err := f.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	if got := apart(keptAsFound(t, f, "after it was undone")); got != 0 {
		t.Errorf("%d groups are settled after the undo, want none", got)
	}
	account := kerneltest.All(t, f, kernel.Accounts)[0]
	account.Name = "Renamed"
	kerneltest.Seed(t, f, kernel.Accounts, account)
	kerneltest.Seed(t, f, kernel.PayeeAliases, domain.PayeeAlias{ID: "a", RawPayee: "Shop", Display: "The Shop"})
	keptAsFound(t, f, "after other names")
}

// TestStampsAsReadOneByOne checks that a group carries the stamp of what is stored for each entry.
func TestStampsAsReadOneByOne(t *testing.T) {
	f, api := decade(t)
	page, err := api.Page(t.Context(), duplicates.View{})
	if err != nil {
		t.Fatal(err)
	}
	both := 0
	_, err = kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (bool, error) {
		all, err := kernelread.Copies(r)
		if err != nil {
			return false, err
		}
		want := map[string]kernel.Stamp{}
		for _, copies := range all {
			for _, e := range copies.Entries {
				stamp, err := kernel.StampOf(r, kernel.Transactions, e.From.ID)
				if err != nil {
					return false, err
				}
				if e.To != nil {
					both++
					other, err := kernel.StampOf(r, kernel.Transactions, e.To.ID)
					if err != nil {
						return false, err
					}
					stamp += "+" + other
				}
				want[e.ID()] = stamp
			}
		}
		for _, list := range [][]duplicates.Group{page.Likely, page.Unclear, page.Kept} {
			for _, g := range list {
				for _, e := range g.Entries {
					if e.Stamp == "" || e.Stamp != want[e.TransactionID] {
						t.Errorf("stamp of %s = %q, want %q", e.TransactionID, e.Stamp, want[e.TransactionID])
					}
				}
			}
		}
		return true, nil
	})
	if err != nil || both == 0 {
		t.Fatalf("%d entries are transfers: %v", both, err)
	}
}
