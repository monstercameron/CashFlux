// SPDX-License-Identifier: MIT

package transactions_test

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

func TestBulkAddOnlySystemOrBlankTagLeavesEntryUnchanged(t *testing.T) {
	for _, tc := range []struct {
		name string
		have []string
		add  []string
		want int
		tags []string
	}{
		{"system tag on reversed order", []string{"holiday", "needs-review"}, []string{"needs-review"}, 0, []string{"holiday", "needs-review"}},
		{"system tag already first", []string{"needs-review", "holiday"}, []string{"needs-review"}, 0, []string{"needs-review", "holiday"}},
		{"blank tag on reversed order", []string{"holiday", "needs-review"}, []string{"   "}, 0, []string{"holiday", "needs-review"}},
		{"existing person tag", []string{"holiday", "needs-review"}, []string{"holiday"}, 0, []string{"holiday", "needs-review"}},
		{"existing person tag case", []string{"holiday", "needs-review"}, []string{"Holiday"}, 0, []string{"holiday", "needs-review"}},
		{"system plus new person tag", []string{"holiday", "needs-review"}, []string{"needs-review", "summer"}, 1, []string{"needs-review", "holiday", "summer"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, api := household(t)
			n := spent("new", "Outfitter", "fun", day(12), 10_00)
			n.Tags = slices.Clone(tc.have)
			kerneltest.Seed(t, f, kernel.Transactions, n)
			refs, err := api.Refs(t.Context(), []string{"new"})
			if err != nil {
				t.Fatal(err)
			}
			preview, err := api.PreviewChange(t.Context(), transactions.Change{Transactions: refs, AddTags: tc.add})
			if err != nil {
				t.Fatal(err)
			}
			if preview.Changed != tc.want {
				t.Errorf("preview Changed = %d, want %d", preview.Changed, tc.want)
			}
			receipt, err := api.Change(t.Context(), transactions.Change{Transactions: refs, AddTags: tc.add})
			if err != nil {
				t.Fatal(err)
			}
			if len(receipt.Changes) != tc.want {
				t.Errorf("receipt Changes = %d (%+v), want %d", len(receipt.Changes), receipt.Changes, tc.want)
			}
			got := record(t, f, kernel.Transactions, "new").Tags
			if !slices.Equal(got, tc.tags) {
				t.Errorf("stored tags = %q, want %q", got, tc.tags)
			}
		})
	}
}
