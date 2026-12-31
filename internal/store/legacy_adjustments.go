// SPDX-License-Identifier: MIT

package store

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
)

// migrateLegacyBalanceAdjustments stamps BalanceCheckpointAt on v1 balance and market adjustment
// rows that were saved with adjustment tags and ExcludeFromReports before BalanceCheckpointAt
// existed, so every area treats them as balance corrections rather than income or spending.
func migrateLegacyBalanceAdjustments(ds Dataset) Dataset {
	if len(ds.Transactions) == 0 {
		return ds
	}
	changed := false
	for i := range ds.Transactions {
		t := ds.Transactions[i]
		if !t.BalanceCheckpointAt.IsZero() || !t.IsLegacyAdjustment() {
			continue
		}
		if !changed {
			ds.Transactions = slices.Clone(ds.Transactions)
			changed = true
		}
		at := dateutil.CalendarDayUTC(t.Date)
		if at.IsZero() {
			at = time.Date(1970, time.January, 1, 0, 0, 0, 0, time.UTC)
		}
		ds.Transactions[i].BalanceCheckpointAt = at
	}
	return ds
}
