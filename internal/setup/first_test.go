// SPDX-License-Identifier: MIT

package setup

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func TestFirstStepsAreDoneWithOneRecord(t *testing.T) {
	got := FirstSteps([]domain.Account{{ID: "a"}}, 0, 12, 0)
	want := []FirstState{{FirstAccount, true}, {FirstTransaction, false}, {FirstBudget, true}, {FirstGoal, false}}
	if !slices.Equal(got, want) {
		t.Errorf("FirstSteps = %v, want %v", got, want)
	}
}

// An archived account holds nothing to plan with (#738).
func TestOnlyAnAccountInUseCounts(t *testing.T) {
	used, old := domain.Account{ID: "used"}, domain.Account{ID: "old", Archived: true}
	for _, c := range []struct {
		name     string
		accounts []domain.Account
		inUse    int
		archived bool
	}{
		{"no account", nil, 0, false},
		{"one in use", []domain.Account{used}, 1, false},
		{"one of each", []domain.Account{old, used}, 1, false},
		{"all archived", []domain.Account{old, old}, 0, true},
	} {
		if got := InUse(c.accounts); got != c.inUse {
			t.Errorf("%s: %d in use, want %d", c.name, got, c.inUse)
		}
		if got := AllArchived(c.accounts); got != c.archived {
			t.Errorf("%s: all archived = %v", c.name, got)
		}
		if got := FirstSteps(c.accounts, 0, 0, 0)[0]; got != (FirstState{FirstAccount, c.inUse > 0}) {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
}
