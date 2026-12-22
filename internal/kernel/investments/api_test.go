// SPDX-License-Identifier: MIT

package investments_test

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/investments"
)

// A page offers these as they are, so none may be there twice, and the standard is not a choice.
func TestChoices(t *testing.T) {
	classes, uses, windows := investments.Classes(), investments.ColumnUses(), investments.Windows()
	if slices.Contains(classes, investments.Unsorted) {
		t.Error("nobody chooses to leave a holding unsorted")
	}
	if uses[0] != investments.NotUsed {
		t.Errorf("columns start as %q", uses[0])
	}
	if windows[len(windows)-1] != investments.AllTime {
		t.Errorf("windows end with %d months", windows[len(windows)-1])
	}
	slices.Sort(classes)
	slices.Sort(uses)
	slices.Sort(windows)
	if len(slices.Compact(classes)) != 8 || len(slices.Compact(uses)) != 8 || len(slices.Compact(windows)) != 6 {
		t.Error("a choice is there twice")
	}
}

// Until the logic is here, the app shows that the page is being rebuilt.
func TestNotMovedYet(t *testing.T) {
	if investments.New(nil) != nil || investments.Reactions() != nil || investments.Invariants() != nil {
		t.Error("replace this test with those of the area")
	}
}
