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
	if len(slices.Compact(classes)) != 8 || len(slices.Compact(uses)) != 11 || len(slices.Compact(windows)) != 6 {
		t.Error("a choice is there twice")
	}
}

// People read this text in the problems and on the page, so it has neither zeros nor a rounded end.
func TestDecimalText(t *testing.T) {
	for number, want := range map[investments.Decimal]string{
		one: "1", 150_000_000: "1.5", 1: "0.00000001", 0: "0", -25_000_000: "-0.25",
	} {
		if got := number.String(); got != want {
			t.Errorf("%d is written %q, want %q", int64(number), got, want)
		}
	}
}
