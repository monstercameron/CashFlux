// SPDX-License-Identifier: MIT

package txntable

import "testing"

func TestSearchMatchHint234(t *testing.T) {
	// Self-explanatory description returns "".
	if got := SearchMatchHint("Greenfield", "Greenfield Market", "Greenfield Market", "Greenfield Market", "", nil); got != "" {
		t.Fatalf("self-explanatory row got %q, want empty", got)
	}
	// Generic description with matching merchant surfaces Merchant hint.
	if got := SearchMatchHint("Greenfield", "Groceries", "Greenfield Market", "Greenfield Market", "", nil); got != "Merchant: Greenfield Market" {
		t.Fatalf("merchant match got %q, want Merchant: Greenfield Market", got)
	}
	// Matching note surfaces Note hint.
	if got := SearchMatchHint("birthday", "Target", "Target", "Target", "Mom's birthday gift", nil); got != "Note: Mom's birthday gift" {
		t.Fatalf("note match got %q, want Note: Mom's birthday gift", got)
	}
	// Matching tag surfaces Tag hint.
	if got := SearchMatchHint("vacation", "Hotel", "Hotel", "Hotel", "", []string{"vacation-2026"}); got != "Tag: #vacation-2026" {
		t.Fatalf("tag match got %q, want Tag: #vacation-2026", got)
	}
}
