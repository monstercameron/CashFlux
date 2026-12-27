// SPDX-License-Identifier: MIT

package assistant

import (
	"slices"
	"strconv"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// findingsDeps lists every storage table read by readPageBooks and computeFindings.
var findingsDeps = []string{
	kernel.SettingsTable,
	kernel.SettingValues.Table(),
	kernel.Values.Table(),
	kernel.Accounts.Table(),
	kernel.Transactions.Table(),
	kernel.TxnLinks.Table(),
	kernel.Recurring.Table(),
	kernel.Cancellations.Table(),
	kernel.Categories.Table(),
	kernel.Budgets.Table(),
	kernel.Goals.Table(),
	kernel.PayeeAliases.Table(),
	kernel.History.Table(),
}

func findingsCacheKey(now time.Time) string {
	zoneName, zoneOffset := now.Zone()
	return dateutil.CalendarDayUTC(now).Format(time.DateOnly) + "|" + zoneName + "|" + strconv.Itoa(zoneOffset)
}

func cachedFindings(r kernel.Reader, now time.Time) (found, error) {
	return kernel.Cached(r, "assistant.findings", findingsCacheKey(now), findingsDeps, cloneFound, func() (found, error) {
		if err := kernel.Turn(r); err != nil {
			return found{}, err
		}
		b, err := readPageBooks(r, now)
		if err != nil {
			return found{}, err
		}
		return b.computeFindings()
	})
}

func cloneFound(in found) found {
	return found{
		list:      cloneFindings(in.list),
		unchecked: slices.Clone(in.unchecked),
	}
}

func cloneFindings(in []Finding) []Finding {
	if in == nil {
		return nil
	}
	out := make([]Finding, len(in))
	for i, f := range in {
		f.Says.Currencies = slices.Clone(f.Says.Currencies)
		f.Each = cloneFindings(f.Each)
		out[i] = f
	}
	return out
}
