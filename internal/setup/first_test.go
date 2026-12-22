// SPDX-License-Identifier: MIT

package setup

import (
	"slices"
	"testing"
)

func TestFirstStepsAreDoneWithOneRecord(t *testing.T) {
	got := FirstSteps(1, 0, 12, 0)
	want := []FirstState{{FirstAccount, true}, {FirstTransaction, false}, {FirstBudget, true}, {FirstGoal, false}}
	if !slices.Equal(got, want) {
		t.Errorf("FirstSteps = %v, want %v", got, want)
	}
}
