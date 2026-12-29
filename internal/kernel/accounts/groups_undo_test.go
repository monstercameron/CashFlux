// SPDX-License-Identifier: MIT

package accounts_test

import (
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
)

// TestAGroupThatComesBackLeavesWhatWasPutElsewhere takes back that a group was deleted after one of its accounts was put
// into another one. The account stays where it was put last, and the rest of the group comes back.
func TestAGroupThatComesBackLeavesWhatWasPutElsewhere(t *testing.T) {
	f, api := household(t, ruled)
	ctx := t.Context()
	do := func(receipt kernel.Receipt, err error) kernel.Receipt {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return receipt
	}
	in := func() map[string][]string {
		t.Helper()
		groups, err := kernel.Query(ctx, f.Kernel, func(r kernel.Reader) (map[string][]string, error) {
			rows, err := kernel.List(r, kernel.AccountGroups)
			out := map[string][]string{}
			for _, g := range rows {
				out[g.ID] = g.AccountIDs
			}
			return out, err
		})
		if err != nil {
			t.Fatal(err)
		}
		return groups
	}
	do(api.AddGroup(ctx, accounts.GroupDraft{ID: "old", Name: "Old", AccountIDs: []string{"checking", "savings"}}))
	removed := do(api.RemoveGroup(ctx, "old"))
	do(api.AddGroup(ctx, accounts.GroupDraft{ID: "new", Name: "New", AccountIDs: []string{"checking"}}))
	before := f.Store.Dump()

	back := do(f.Kernel.Undo(ctx, removed))
	if got, want := in(), map[string][]string{"old": {"savings"}, "new": {"checking"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("after the undo the groups are %v, want %v", got, want)
	}
	do(f.Kernel.Undo(ctx, back))
	if !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Error("putting it back is not exact")
	}
}
