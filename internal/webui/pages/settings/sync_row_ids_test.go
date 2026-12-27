// SPDX-License-Identifier: MIT

package settings

import (
	"context"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

func TestSyncConflictRowIDsStayUniqueBeyond26Changes(t *testing.T) {
	ctx := context.Background()

	drops := make([]settings.DroppedChange, 40)
	for i := range drops {
		drops[i] = settings.DroppedChange{Kind: "updated", Name: "Coffee"}
	}
	dropRows := combineDropsRows(ctx, drops, true)
	if len(dropRows) != 40 {
		t.Fatalf("combineDropsRows len = %d, want 40", len(dropRows))
	}
	seen := make(map[string]bool, len(dropRows))
	for _, r := range dropRows {
		if seen[r.ID] {
			t.Fatalf("duplicate combine-drop row ID %q", r.ID)
		}
		seen[r.ID] = true
	}

	diffs := make([]settings.Difference, 30)
	for i := range diffs {
		diffs[i] = settings.Difference{Record: "transaction", Name: "Coffee"}
	}
	diffRows := differenceRows(ctx, settings.Conflict{ID: "c1", Differences: diffs})
	seenDiff := make(map[string]bool, len(diffRows))
	for _, r := range diffRows {
		if seenDiff[r.ID] {
			t.Fatalf("duplicate difference row ID %q", r.ID)
		}
		seenDiff[r.ID] = true
	}
}
