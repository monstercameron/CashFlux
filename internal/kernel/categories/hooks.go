// SPDX-License-Identifier: MIT

package categories

import "github.com/monstercameron/CashFlux/internal/kernel"

// Reactions returns the consequences this area adds to other areas' commands.
func Reactions() []kernel.Hook { return nil }

// Invariants returns the rules every command must leave intact.
func Invariants() []kernel.Hook {
	return []kernel.Hook{
		kernel.Keep("categories.tree", []string{kernel.Categories.Table()}, tree),
		kernel.KeepOnUndo("categories.names", []string{kernel.Categories.Table()}, names),
		kernel.Keep("categories.kinds", []string{
			kernel.Categories.Table(), kernel.Transactions.Table(), kernel.Recurring.Table(), kernel.Goals.Table(),
			kernel.Budgets.Table(), kernel.SettingValues.Table(),
		}, kinds),
	}
}
