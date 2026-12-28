// SPDX-License-Identifier: MIT

package i18n

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/integrity"
)

// Activity says of every check of the books what would be wrong after an Undo. Those that only ask to look at
// something, and a statement that has to be matched again, stand in no Undo's way.
func TestEveryCheckOfTheBooksHasWording(t *testing.T) {
	harmless := []integrity.Check{integrity.CheckTransferUnlinked, integrity.CheckGoalOverfunded, integrity.CheckLiabilitySign, integrity.CheckReconcileDrift}
	for _, check := range integrity.Checks {
		if _, worded := activityKernelKeys["activity.rule."+string(check)]; worded == slices.Contains(harmless, check) {
			t.Errorf("%s: wording %v", check, worded)
		}
	}
}
