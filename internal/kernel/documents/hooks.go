// SPDX-License-Identifier: MIT

package documents

import "github.com/monstercameron/CashFlux/internal/kernel"

// Reactions returns the consequences this area adds to other areas' commands.
func Reactions() []kernel.Hook {
	return []kernel.Hook{{Name: "documents.remember", Tables: []string{kernel.Transactions.Table()}, Run: noticeDeleted}}
}

// Invariants returns the rules every command must leave intact.
func Invariants() []kernel.Hook { return nil }
