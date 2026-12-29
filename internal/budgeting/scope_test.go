// SPDX-License-Identifier: MIT

package budgeting

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func TestScopeOfEmptyBudget(t *testing.T) {
	got := ScopeOf(domain.Budget{ID: "b1"}, nil)
	if !got.IsEmpty() {
		t.Errorf("IsEmpty = false for %+v, want true", got)
	}
}

// The scope must be the same set the bar counts against: whatever ScopeOf
// returns, TracksCategory-or-descendant must accept, and vice versa.
func TestScopeOfMatchesTheRollupCover(t *testing.T) {
	b := domain.Budget{ID: "b1", CategoryID: "transport"}
	desc := map[string]bool{"gas": true}
	covers := func(id string) bool { return b.TracksCategory(id) || desc[id] }

	scope := ScopeOf(b, desc)
	for _, id := range scope.CategoryIDs {
		if !covers(id) {
			t.Errorf("scope includes %q but the rollup cover rejects it", id)
		}
	}
	for _, id := range []string{"transport", "gas"} {
		found := false
		for _, got := range scope.CategoryIDs {
			if got == id {
				found = true
			}
		}
		if !found {
			t.Errorf("the rollup counts %q but the scope omits it", id)
		}
	}
}
