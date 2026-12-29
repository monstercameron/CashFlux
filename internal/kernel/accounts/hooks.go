// SPDX-License-Identifier: MIT

package accounts

import "github.com/monstercameron/CashFlux/internal/kernel"

// Reactions returns the consequences this area adds to other areas' commands.
func Reactions() []kernel.Hook {
	return []kernel.Hook{
		{Name: "accounts.markEntries", Tables: []string{kernel.Transactions.Table(), kernel.BalanceSnapshots.Table()}, Run: markEntries},
		{Name: "accounts.hearSaid", Tables: []string{kernel.Transactions.Table(), kernel.Accounts.Table()}, Run: hearSaid},
		holdsSaid("accounts.holdSaid"),
		{Name: "accounts.keepPayments", Tables: []string{kernel.Accounts.Table()}, Run: keepPayments},
		{Name: "accounts.reopen", Tables: []string{kernel.Transactions.Table(), kernel.Accounts.Table()}, Run: reopen, Mends: true},
		{Name: "accounts.stayInGroup", Tables: []string{kernel.AccountGroups.Table()}, Run: stayInGroup, Mends: true},
	}
}

// LateReactions returns those that come after the interest of loans was booked, which can lie before a day of which
// somebody said the balance.
func LateReactions() []kernel.Hook { return []kernel.Hook{holdsSaid("accounts.holdSaidAgain")} }

// Invariants returns the rules every command must leave intact.
func Invariants() []kernel.Hook {
	return []kernel.Hook{
		{Name: "accounts.keepSign", Tables: []string{kernel.Transactions.Table(), kernel.BalanceSnapshots.Table()}, Run: keepSign},
		{Name: "accounts.keepConverted", Tables: []string{kernel.Accounts.Table()}, Run: keepConverted},
		{Name: "accounts.keepMeaning", Tables: []string{
			kernel.Accounts.Table(), kernel.Transactions.Table(), kernel.Holdings.Table(), kernel.RealizedSales.Table(),
			kernel.Recurring.Table(), kernel.Goals.Table(), kernel.Earmarks.Table(), kernel.DebtPayments.Table(), kernel.SweepRules.Table(),
			kernel.Workflows.Table(), kernel.Rules.Table(), kernel.Values.Table(), kernel.SettingValues.Table(),
		}, Run: keepMeaning},
		kernel.KeepOnUndo("accounts.handles", []string{kernel.Accounts.Table()}, handles),
	}
}
