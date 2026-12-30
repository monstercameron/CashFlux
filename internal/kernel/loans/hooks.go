// SPDX-License-Identifier: MIT

package loans

import "github.com/monstercameron/CashFlux/internal/kernel"

// Reactions returns the consequences this area adds to other areas' commands.
func Reactions() []kernel.Hook {
	return []kernel.Hook{
		{Name: "loans.bookShares", Tables: []string{kernel.Transactions.Table(), kernel.Accounts.Table(), kernel.Recurring.Table(), kernel.Values.Table()}, Run: bookShares, Mends: true},
	}
}

// Invariants returns the rules every command must leave intact.
func Invariants() []kernel.Hook { return nil }
