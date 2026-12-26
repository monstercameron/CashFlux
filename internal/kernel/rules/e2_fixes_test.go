// SPDX-License-Identifier: MIT

package rules_test

import (
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/rules"
)

func TestAddRefusesExactDuplicateRule(t *testing.T) {
	_, api := household(t)
	first := rules.Draft{ID: "r1", Text: "Acme Coffee", Category: "out"}
	if _, err := api.Add(t.Context(), first); err != nil {
		t.Fatalf("first add: %v", err)
	}
	dup := rules.Draft{ID: "r2", Text: "acme coffee", Category: "out"}
	_, err := api.Add(t.Context(), dup)
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) || len(invalid.Problems) != 1 || invalid.Problems[0].Code != "rules.problem.duplicate" {
		t.Fatalf("got %v, want rules.problem.duplicate", err)
	}
	// Repeating the same ID remains idempotent.
	if _, err := api.Add(t.Context(), first); err != nil {
		t.Fatalf("idempotent re-add failed: %v", err)
	}
}
