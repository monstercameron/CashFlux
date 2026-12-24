// SPDX-License-Identifier: MIT

package randomtest

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
)

const corrected = "Balance adjustment"

func day(at time.Time) string {
	if at.IsZero() {
		return "-"
	}
	return at.Format(time.DateOnly)
}

// missingFor pairs what Home says is short with what Allocate calls it.
var missingFor = map[dashboard.SpendState]allocation.ShortKind{
	dashboard.Short: allocation.ShortBills, dashboard.AsideShort: allocation.ShortAside, dashboard.GoalsShort: allocation.ShortGoals, dashboard.KeepShort: allocation.ShortKeep,
}
