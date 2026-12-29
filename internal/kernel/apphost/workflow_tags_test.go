// SPDX-License-Identifier: MIT

package apphost

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestWorkflowTagsAreCutAtCommas checks that typing comma-separated tags into a workflow's
// "Add a tag" step creates separate tags, matching the other forms, so filtering finds them.
func TestWorkflowTagsAreCutAtCommas(t *testing.T) {
	r := newTxnRun(t, 5, 1, map[string]int{})
	_, err := r.h.Workflows.Add(r.ctx, workflows.Draft{
		ID: "w", Name: "Tag travel", On: true,
		Start:   workflows.Start{Kind: workflows.StartTxnAdded},
		Actions: []workflows.Action{{Kind: workflows.ActionAddTag, Tag: "travel, work, travel"}},
	})
	r.ok(err)
	five := money.New(500, "USD")
	_, err = r.h.Transactions.Add(r.ctx, transactions.Draft{
		ID: "a", AccountID: "chk", Amount: &five, CategoryID: "c-food", Payee: "Cafe", Day: r.h.Kernel.Today(),
	})
	r.ok(err)
	f := r.openForm("a")
	if !slices.Equal(f.Tags, []string{"travel", "work"}) {
		t.Fatalf("tags = %q, want [travel work]", f.Tags)
	}
	page, err := r.h.Transactions.Page(r.ctx, transactions.View{Tags: []string{"travel", "work"}, Time: transactions.Time{Kind: transactions.AllDays}})
	r.ok(err)
	if page.Count != 1 {
		t.Fatalf("filter by [travel work] count = %d, want 1", page.Count)
	}
}
