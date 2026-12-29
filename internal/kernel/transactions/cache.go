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
		kernel.Members.Table(), kernel.Institutions.Table(), kernel.Budgets.Table(),
		kernel.Recurring.Table(), kernel.Events.Table(),
	}
	twiceDeps = []string{
		kernel.Transactions.Table(), kernel.Accounts.Table(), kernel.TxnLinks.Table(),
		kernel.Recurring.Table(), kernel.PayeeAliases.Table(), kernel.SettingsTable, kernel.Values.Table(),
		kernel.Documents.Table(),
	}
	paidDeps = []string{
		kernel.Transactions.Table(), kernel.TxnLinks.Table(), kernel.PayeeAliases.Table(), kernel.SettingsTable,
	}
	habitsDeps = []string{
		kernel.Transactions.Table(), kernel.Categories.Table(), kernel.PayeeAliases.Table(),
	}
	shopsDeps = []string{
		kernel.Transactions.Table(), kernel.PayeeAliases.Table(),
	}
	waitingDeps = []string{
		kernel.Transactions.Table(), kernel.Accounts.Table(), kernel.Categories.Table(),
		kernel.Members.Table(), kernel.TxnLinks.Table(), kernel.PayeeAliases.Table(),
		kernel.Rules.Table(), kernel.SettingsTable,
		kernel.SettingValues.Table(), kernel.Values.Table(),
	}
	calendarDeps = []string{
		kernel.Transactions.Table(), kernel.Accounts.Table(), kernel.TxnLinks.Table(),
		kernel.SettingsTable, kernel.SettingValues.Table(),
	}
)

type twiceCached struct {
	count  int
	double map[string]bool
}

func cloneCounter(in counted.Counter) counted.Counter { return in.Clone() }
func cloneUnlinked(in transferpair.Unlinked) transferpair.Unlinked {
	return transferpair.Unlinked{
		Orphans: maps.Clone(in.Orphans),
		Maybe:   maps.Clone(in.Maybe),
	}
}
func cloneTwice(in twiceCached) twiceCached {
	return twiceCached{count: in.count, double: maps.Clone(in.double)}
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
	in.Bills = slices.Clone(in.Bills)
	in.Events = slices.Clone(in.Events)
	return in
}
func cloneDaySums(in []DaySum) []DaySum {
	if len(in) == 0 {
		return nil
	}
	out := slices.Clone(in)
	for i := range out {
		out[i].Total.Missing = slices.Clone(out[i].Total.Missing)
		out[i].Spent.Missing = slices.Clone(out[i].Spent.Missing)
		out[i].In.Missing = slices.Clone(out[i].In.Missing)
		out[i].Back.Missing = slices.Clone(out[i].Back.Missing)
	}
	return out
}
func cloneCalendar(in Calendar) Calendar {
	in.Days = cloneDaySums(in.Days)
	in.Weeks = cloneDaySums(in.Weeks)
	in.ChosenDays = cloneDaySums(in.ChosenDays)
	in.ChosenTotal.Missing = slices.Clone(in.ChosenTotal.Missing)
	in.Chosen = slices.Clone(in.Chosen)
	return in
}
