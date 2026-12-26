// SPDX-License-Identifier: MIT

package rules

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func TestDifferenceHandlesShorterFiledTags(t *testing.T) {
	h := &household{categories: map[string]domain.Category{}}
	before := domain.Transaction{Tags: []string{"old-a", "old-b", "keep"}}
	after := domain.Transaction{Tags: []string{"keep", "new"}}
	got := h.difference(before, after)
	if !slices.Equal(got.Tags, []string{"new"}) {
		t.Fatalf("got tags %v, want [new]", got.Tags)
	}
}
