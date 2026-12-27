// SPDX-License-Identifier: MIT

package transactions

import "github.com/monstercameron/CashFlux/internal/kernel"

// Reactions returns the consequences this area adds to other areas' commands.
func Reactions() []kernel.Hook {
	return []kernel.Hook{
		{Name: "transactions.unlink", Tables: []string{kernel.Transactions.Table()}, Run: unlink},
		{Name: "transactions.money-back", Tables: []string{kernel.Transactions.Table()}, Run: followMoneyBack},
	}
}

// Invariants returns the rules every command must leave intact.
func Invariants() []kernel.Hook { return nil }
