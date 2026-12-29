// SPDX-License-Identifier: MIT

package budgetview

import (
	"github.com/monstercameron/CashFlux/internal/budgeting"
)

// PoolInput carries the budget plan facts used by the summary pool indicators.
type PoolInput struct {
	Method    budgeting.Methodology
	Expected  int64
	Rollover  int64
	Budgeted  int64
	Fixed     int64
	PlanKnown bool
}

// PoolPreparation is the checked, method-specific unallocated pool. Amount is
// meaningful only when Known and HasPool are both true; zero is then a known
// empty pool. Envelope and other non-pool methods are known to have no pool.
type PoolPreparation struct {
	Known   bool
	Amount  int64
	HasPool bool
	Error   error
}
