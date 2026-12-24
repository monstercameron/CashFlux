// SPDX-License-Identifier: MIT

package transactions

import (
	"maps"
	"slices"

	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/transferpair"
)

// Dependency tables for derived answers stored in kernel.Cached.
var (
	counterDeps = []string{kernel.Transactions.Table(), kernel.TxnLinks.Table(), kernel.SettingsTable}
	sidesDeps   = []string{kernel.Transactions.Table(), kernel.Accounts.Table(), kernel.SettingsTable}
	pairsDeps   = []string{kernel.Transactions.Table(), kernel.Accounts.Table(), kernel.SettingsTable}
	choicesDeps = []string{
		kernel.Transactions.Table(), kernel.Accounts.Table(), kernel.Categories.Table(),
		kernel.Members.Table(), kernel.Institutions.Table(), kernel.Budgets.Table(), kernel.Events.Table(),
	}
	twiceDeps = []string{
		kernel.Transactions.Table(), kernel.Accounts.Table(), kernel.TxnLinks.Table(),
		kernel.Recurring.Table(), kernel.PayeeAliases.Table(), kernel.SettingsTable, kernel.Values.Table(),
	}
	paidDeps = []string{
		kernel.Transactions.Table(), kernel.Accounts.Table(), kernel.PayeeAliases.Table(), kernel.SettingsTable,
	}
	waitingDeps = []string{
		kernel.Transactions.Table(), kernel.Accounts.Table(), kernel.Categories.Table(),
		kernel.Members.Table(), kernel.DebtPayments.Table(), kernel.TxnLinks.Table(), kernel.PayeeAliases.Table(),
		kernel.Rules.Table(), kernel.Recurring.Table(), kernel.SettingsTable,
		kernel.SettingValues.Table(), kernel.Values.Table(),
	}
)

type twiceCached struct {
	count  int
	double map[string]bool
}

func cloneCounter(in counted.Counter) counted.Counter     { return in.Clone() }
func cloneSides(in transferpair.Sides) transferpair.Sides { return in.Clone() }
func cloneUnlinked(in transferpair.Unlinked) transferpair.Unlinked {
	return transferpair.Unlinked{
		Orphans: maps.Clone(in.Orphans),
		Maybe:   maps.Clone(in.Maybe),
	}
}
func cloneTwice(in twiceCached) twiceCached {
	return twiceCached{count: in.count, double: maps.Clone(in.double)}
}
func clonePaid(in map[habit][]paidItem) map[habit][]paidItem {
	if in == nil {
		return nil
	}
	out := make(map[habit][]paidItem, len(in))
	for k, v := range in {
		out[k] = slices.Clone(v)
	}
	return out
}
func cloneConcern(in Concern) Concern {
	in.Tiers = slices.Clone(in.Tiers)
	in.Missing = slices.Clone(in.Missing)
	return in
}
func cloneChoices(in Choices) Choices {
	in.Accounts = slices.Clone(in.Accounts)
	in.Categories = slices.Clone(in.Categories)
	in.Members = slices.Clone(in.Members)
	in.Tags = slices.Clone(in.Tags)
	in.Banks = slices.Clone(in.Banks)
	in.Kinds = slices.Clone(in.Kinds)
	in.Sources = slices.Clone(in.Sources)
	in.Budgets = slices.Clone(in.Budgets)
	in.Events = slices.Clone(in.Events)
	return in
}
