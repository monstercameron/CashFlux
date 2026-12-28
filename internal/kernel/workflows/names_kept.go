// SPDX-License-Identifier: MIT

package workflows

import (
	"maps"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// namesDeps lists every table that kernelread.Conditions can read, also those it reads only when a figure needs them,
// such as the history for a payment that was taken back.
var namesDeps = []string{
	kernel.SettingsTable, kernel.SettingValues.Table(), kernel.Values.Table(), kernel.Accounts.Table(), kernel.BalanceSnapshots.Table(),
	kernel.Transactions.Table(), kernel.TxnLinks.Table(), kernel.Recurring.Table(), kernel.Cancellations.Table(),
	kernel.Members.Table(), kernel.Budgets.Table(), kernel.Goals.Table(), kernel.Earmarks.Table(), kernel.Tasks.Table(),
	kernel.Categories.Table(), kernel.PayeeAliases.Table(), kernel.CustomFields.Table(), kernel.Molecules.Table(),
	kernel.Formulas.Table(), kernel.Plans.Table(), kernel.AccountGroups.Table(), kernel.Events.Table(), kernel.History.Table(),
}

// readNames returns every name a formula can use, also of figures that cannot be worked out right now because an exchange
// rate is missing. To know which can, all of them are worked out, so the answer is kept until something changes.
func readNames(r kernel.Reader, now time.Time) (names, error) {
	return kernel.Cached(r, "workflows.names", dateutil.DayZoneKey(now), namesDeps, names.clone, func() (names, error) { return findNames(r, now) })
}

func (n names) clone() names {
	return names{general: maps.Clone(n.general), transaction: maps.Clone(n.transaction), figures: maps.Clone(n.figures)}
}
