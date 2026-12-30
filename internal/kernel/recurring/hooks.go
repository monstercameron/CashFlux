// SPDX-License-Identifier: MIT

package recurring

import "github.com/monstercameron/CashFlux/internal/kernel"

// Reactions returns the consequences this area adds to other areas' commands.
func Reactions() []kernel.Hook {
	return []kernel.Hook{
		{Name: "recurring.keepAmounts", Tables: []string{kernel.Recurring.Table()}, Run: keepAmounts},
		{Name: "recurring.keepHistory", Tables: []string{kernel.Recurring.Table(), kernel.Cancellations.Table()}, Run: keepHistory},
		{Name: "recurring.forget", Tables: []string{kernel.Recurring.Table()}, Run: forget},
		{Name: "recurring.reopen", Tables: []string{kernel.Transactions.Table(), kernel.TxnLinks.Table()}, Run: reopen},
		{Name: "recurring.match", Tables: []string{kernel.Transactions.Table(), kernel.Recurring.Table()}, Run: matchChanged},
		{Name: "recurring.rememberDebts", Tables: []string{kernel.TxnLinks.Table()}, Run: rememberDebts},
		{Name: "recurring.setAside", Tables: []string{kernel.Recurring.Table(), kernel.TxnLinks.Table(), kernel.Values.Table(), kernel.Cancellations.Table(), kernel.Transactions.Table(), kernel.Accounts.Table()}, Run: setAside},
	}
}

// Invariants returns the rules every command must leave intact.
func Invariants() []kernel.Hook {
	return []kernel.Hook{kernel.Keep("recurring.oneMatch", []string{kernel.TxnLinks.Table()}, oneMatch)}
}
