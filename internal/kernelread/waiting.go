// SPDX-License-Identifier: MIT

package kernelread

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/reviewqueue"
)

// Waiting says which transactions wait for a decision. Review lists them and Home counts them, so both ask
// here. The day does not matter: a payment dated after today needs a category as well.
type Waiting struct {
	// Exists says which categories there are. A payment in one that is gone waits like one without.
	Exists func(categoryID string) bool
	// Orphans are the transfers without their other side, by id.
	Orphans map[string]bool
	// Asides are what somebody put off or is done with.
	Asides reviewqueue.Resolutions
	Now    time.Time
}

// Has reports whether a transaction waits.
func (w Waiting) Has(t domain.Transaction) bool {
	switch {
	case w.Asides.Suppressed(t.ID, w.Now):
		return false
	case t.IsTransfer():
		return w.Orphans[t.ID]
	case t.HasSplits() && (!t.SplitsReconcile() || !t.ExcludeFromReports && t.NeedsCategory(w.Exists)):
		return true
	}
	if !w.Exists(t.CategoryID) {
		t.CategoryID = ""
	}
	return reviewqueue.Needs(t)
}
