// SPDX-License-Identifier: MIT

package cardgraph

import (
	"errors"
	"testing"
)

func testCard(root string) Graph {
	return Graph{Root: NodeID(root)}
}

func TestSaveCard(t *testing.T) {
	base := map[string]Graph{
		"Cash":    testCard("cash"),
		"Savings": testCard("savings"),
	}

	// Empty name refused.
	if _, _, err := SaveCard(base, "", "   ", testCard("x")); !errors.Is(err, ErrCardNameEmpty) {
		t.Fatalf("empty name: got %v, want ErrCardNameEmpty", err)
	}

	// New card cannot replace an existing card (exact or different case).
	for _, name := range []string{"Cash", "cash", "  CASH  "} {
		if _, _, err := SaveCard(base, "", name, testCard("new")); !errors.Is(err, ErrCardNameTaken) {
			t.Errorf("new card %q: got %v, want ErrCardNameTaken", name, err)
		}
	}

	// Editing one card cannot replace another card.
	if _, _, err := SaveCard(base, "Savings", "cash", testCard("overwrite")); !errors.Is(err, ErrCardNameTaken) {
		t.Errorf("editing Savings as cash: got %v, want ErrCardNameTaken", err)
	}

	// Editing a card and saving under its own name updates it without mutating base.
	next, saved, err := SaveCard(base, "Cash", " Cash ", testCard("cash-v2"))
	if err != nil {
		t.Fatalf("update editing card: %v", err)
	}
	if saved != "Cash" || next["Cash"].Root != "cash-v2" || base["Cash"].Root != "cash" {
		t.Fatalf("update editing card: saved=%q next=%v base=%v", saved, next, base)
	}

	// Saving an edited card under a new unused name keeps the old entry intact.
	next, saved, err = SaveCard(base, "Cash", "Checking", testCard("checking"))
	if err != nil {
		t.Fatalf("save as new name: %v", err)
	}
	if saved != "Checking" || next["Checking"].Root != "checking" || next["Cash"].Root != "cash" {
		t.Fatalf("save as new name: saved=%q next=%v", saved, next)
	}

	// Saving an edited card with a case change succeeds when no other card has that name.
	next, saved, err = SaveCard(base, "Cash", "cash", testCard("cash-lower"))
	if err != nil {
		t.Fatalf("case rename: %v", err)
	}
	if saved != "cash" || next["cash"].Root != "cash-lower" {
		t.Fatalf("case rename: saved=%q next=%v", saved, next)
	}

	// Legacy duplicate differing only in case: saving the edited card under its exact name still works.
	legacy := map[string]Graph{"Cash": testCard("upper"), "cash": testCard("lower")}
	next, saved, err = SaveCard(legacy, "Cash", "Cash", testCard("upper-v2"))
	if err != nil {
		t.Fatalf("legacy exact update: %v", err)
	}
	if saved != "Cash" || next["Cash"].Root != "upper-v2" || next["cash"].Root != "lower" {
		t.Fatalf("legacy exact update: saved=%q next=%v", saved, next)
	}

	// Nil library allocates cleanly.
	next, saved, err = SaveCard(nil, "", "First", testCard("first"))
	if err != nil || saved != "First" || next["First"].Root != "first" {
		t.Fatalf("nil lib: saved=%q next=%v err=%v", saved, next, err)
	}
}

func TestDeleteCard(t *testing.T) {
	base := map[string]Graph{
		"Cash": testCard("upper"),
		"cash": testCard("lower"),
	}
	if _, _, err := DeleteCard(base, ""); !errors.Is(err, ErrCardNotFound) {
		t.Errorf("empty delete: got %v, want ErrCardNotFound", err)
	}
	if _, _, err := DeleteCard(base, "Missing"); !errors.Is(err, ErrCardNotFound) {
		t.Errorf("missing delete: got %v, want ErrCardNotFound", err)
	}
	next, deleted, err := DeleteCard(base, "cash")
	if err != nil {
		t.Fatalf("delete chosen card: %v", err)
	}
	if deleted != "cash" {
		t.Errorf("deleted = %q, want cash", deleted)
	}
	if _, exists := next["cash"]; exists {
		t.Error("chosen card was not deleted")
	}
	if next["Cash"].Root != "upper" {
		t.Error("other card differing only in case was deleted")
	}
	if _, exists := base["cash"]; !exists {
		t.Error("DeleteCard mutated the input map")
	}
}
