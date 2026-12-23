// SPDX-License-Identifier: MIT

package documents

import "github.com/monstercameron/CashFlux/internal/kernel"

// Reactions returns the consequences this area adds to other areas' commands. They have to run after all
// those that change transactions.
func Reactions() []kernel.Hook {
	return []kernel.Hook{
		{Name: "documents.sumUp", Tables: []string{kernel.Documents.Table()}, Run: sumUp},
		{Name: "documents.remember", Tables: []string{kernel.Transactions.Table()}, Run: noticeDeleted},
	}
}

// Invariants returns the rules every command must leave intact.
func Invariants() []kernel.Hook { return nil }
