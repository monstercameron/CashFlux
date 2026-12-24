// SPDX-License-Identifier: MIT

package workflow

import "testing"

func TestValidateRejectsSameAccountTransfer(t *testing.T) {
	errs := Validate(Workflow{
		ID: "same", Name: "Invalid", Trigger: Trigger{Kind: TriggerScheduled},
		Actions: []Action{{Kind: ActionTransfer, TransferFromAccountID: "checking", TransferToAccountID: "checking", TransferAmount: 100}},
	})
	if len(errs) == 0 || !contains(errs[0], "different accounts") {
		t.Fatalf("same-account transfer validation = %v", errs)
	}
}

func TestPlanActionTransfer(t *testing.T) {
	a := Action{
		Kind:                  ActionTransfer,
		TransferFromAccountID: "acc-checking",
		TransferToAccountID:   "acc-savings",
		TransferAmount:        10000,
		DedupeKey:             "pyf:wf-1:2026-06",
	}
	e := planAction(a, Context{})
	if e.Kind != ActionTransfer {
		t.Errorf("kind: got %q, want %q", e.Kind, ActionTransfer)
	}
	if e.TransferFromAccountID != a.TransferFromAccountID {
		t.Errorf("from: got %q, want %q", e.TransferFromAccountID, a.TransferFromAccountID)
	}
	if e.TransferToAccountID != a.TransferToAccountID {
		t.Errorf("to: got %q, want %q", e.TransferToAccountID, a.TransferToAccountID)
	}
	if e.TransferAmount != a.TransferAmount {
		t.Errorf("amount: got %d, want %d", e.TransferAmount, a.TransferAmount)
	}
	if e.DedupeKey != a.DedupeKey {
		t.Errorf("dedupeKey: got %q, want %q", e.DedupeKey, a.DedupeKey)
	}
	if e.Summary == "" {
		t.Error("summary should be non-empty")
	}
}

// contains is a substring helper to avoid importing strings in the test.
func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(sub) == 0 ||
		func() bool {
			for i := 0; i <= len(s)-len(sub); i++ {
				if s[i:i+len(sub)] == sub {
					return true
				}
			}
			return false
		}())
}
