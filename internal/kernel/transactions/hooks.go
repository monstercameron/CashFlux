// SPDX-License-Identifier: MIT

package transactions

import "github.com/monstercameron/CashFlux/internal/kernel"

// Reactions returns the consequences this area adds to other areas' commands.
func Reactions() []kernel.Hook {
	return []kernel.Hook{
		{Name: "transactions.unlink", Tables: []string{kernel.Transactions.Table()}, Run: unlink},
		{Name: "transactions.refunds", Tables: []string{kernel.Transactions.Table(), kernel.TxnLinks.Table()}, Run: freeRefunds},
		{Name: "transactions.money-back", Tables: moneyBackTables, Run: followMoneyBack},
	}
}

// LateReactions returns those that run once more after the last area that can file a payment, which are the
// workflows. What the first run left in order they leave alone.
func LateReactions() []kernel.Hook {
	return []kernel.Hook{{Name: "transactions.money-back-late", Tables: moneyBackTables, Run: followMoneyBack}}
}

// Invariants returns the rules every command must leave intact.
func Invariants() []kernel.Hook {
	return []kernel.Hook{
		kernel.Keep("transactions.money-back-income", moneyBackTables, noIncomeOnMoneyBack),
		kernel.KeepOnUndo("transactions.links", []string{kernel.TxnLinks.Table()}, oneGroup),
	}
}
