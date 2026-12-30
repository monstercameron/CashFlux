// SPDX-License-Identifier: MIT

package goals

import (
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/goalbook"
	"github.com/monstercameron/CashFlux/internal/kernelread/rounding"
)

// Reactions returns the consequences this area adds to other areas' commands.
func Reactions() []kernel.Hook {
	return []kernel.Hook{
		{Name: "goals.spend", Tables: []string{kernel.Transactions.Table(), kernel.TxnLinks.Table(), kernel.Goals.Table()}, Run: goalbook.Follow},
		{Name: "goals.mend", Tables: []string{kernel.Transactions.Table(), kernel.TxnLinks.Table(), kernel.Goals.Table()}, Run: goalbook.Mend, Mends: true},
		{Name: "goals.gone", Tables: []string{kernel.Goals.Table()}, Run: gone},
	}
}

// Invariants returns the rules every command must leave intact.
func Invariants() []kernel.Hook {
	return []kernel.Hook{
		kernel.Keep("goals.onePayer", []string{kernel.Goals.Table(), kernel.Accounts.Table()}, onePayer),
		rounding.Once(),
	}
}
