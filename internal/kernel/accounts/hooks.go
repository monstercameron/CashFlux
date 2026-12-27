// SPDX-License-Identifier: MIT

package accounts

import "github.com/monstercameron/CashFlux/internal/kernel"

// Reactions returns the consequences this area adds to other areas' commands.
func Reactions() []kernel.Hook {
	return []kernel.Hook{
		{Name: "accounts.markEntries", Tables: []string{kernel.Transactions.Table(), kernel.BalanceSnapshots.Table()}, Run: markEntries},
		{Name: "accounts.reopen", Tables: []string{kernel.Transactions.Table(), kernel.Accounts.Table()}, Run: reopen},
	}
}

// Invariants returns the rules every command must leave intact.
func Invariants() []kernel.Hook {
	return []kernel.Hook{
		{Name: "accounts.keepSign", Tables: []string{kernel.Transactions.Table(), kernel.BalanceSnapshots.Table()}, Run: keepSign},
	}
}
