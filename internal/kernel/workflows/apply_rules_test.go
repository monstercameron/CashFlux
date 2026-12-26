// SPDX-License-Identifier: MIT

package workflows_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

func TestApplyRulesFillsWithoutOverwritingAndUndoReverts(t *testing.T) {
	f, api := household(t,
		flow("apply", workflow.TriggerManual, does(workflow.Action{Kind: workflow.ActionApplyRules})),
	)
	put(t, f, kernel.Rules, rules.Rule{
		ID:            "r-coffee",
		Match:         "Coffee",
		SetCategoryID: "food",
		Order:         1,
	})
	uncat := purchase("uncat", "Corner Coffee", -450)
	uncat.CategoryID = ""
	already := purchase("already", "Corner Coffee", -550)
	already.CategoryID = "fun"
	put(t, f, kernel.Transactions, uncat, already)

	ran := must[workflows.OldRan](t)(api.Run(t.Context(), "press-1", "apply"))
	if len(ran.Runs) != 1 || ran.Runs[0].Effects[0].State != workflow.EffectDone {
		t.Fatalf("expected applyRules to execute done inline, got %+v", ran.Runs)
	}
	if errands := must[[]workflows.Errand](t)(api.Errands(t.Context())); len(errands) != 0 {
		t.Fatalf("expected no queued errands, got %+v", errands)
	}
	if got := find(t, f, kernel.Transactions, "uncat"); got.CategoryID != "food" {
		t.Errorf("uncategorized txn was not filled: %+v", got)
	}
	if got := find(t, f, kernel.Transactions, "already"); got.CategoryID != "fun" {
		t.Errorf("already-categorized txn was overwritten: %+v", got)
	}

	if _, err := f.Kernel.Undo(t.Context(), ran.Receipt); err != nil {
		t.Fatalf("undo failed: %v", err)
	}
	if got := find(t, f, kernel.Transactions, "uncat"); got.CategoryID != "" {
		t.Errorf("undo did not revert uncategorized txn: %+v", got)
	}
	if got := find(t, f, kernel.Transactions, "already"); got.CategoryID != "fun" {
		t.Errorf("undo disturbed already-categorized txn: %+v", got)
	}
}
