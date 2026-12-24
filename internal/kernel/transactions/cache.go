// SPDX-License-Identifier: MIT

package transactions

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/dedupe"
	"github.com/monstercameron/CashFlux/internal/kernel"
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
		kernel.DebtPayments.Table(), kernel.TxnLinks.Table(), kernel.PayeeAliases.Table(),
		kernel.Rules.Table(), kernel.Recurring.Table(), kernel.SettingsTable,
		kernel.SettingValues.Table(), kernel.Values.Table(),
	}
)

type twiceCached struct {
	copies []dedupe.Copies
	double map[string]bool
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
