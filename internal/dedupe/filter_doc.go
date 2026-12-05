// SPDX-License-Identifier: MIT

package dedupe

import "github.com/monstercameron/CashFlux/internal/domain"

// FilterGroupsBySourceDoc retains only duplicate groups that involve at least
// one transaction imported by docID, keeping any pre-existing ledger
// counterpart inside those groups while excluding unrelated groups from other
// statements or accounts (#173).
func FilterGroupsBySourceDoc(groups []Group, txnByID map[string]domain.Transaction, docID string) []Group {
	if docID == "" {
		return groups
	}
	var out []Group
	for _, g := range groups {
		matched := false
		for _, id := range g.IDs {
			if tx, ok := txnByID[id]; ok && tx.SourceDocID == docID {
				matched = true
				break
			}
		}
		if matched {
			out = append(out, g)
		}
	}
	return out
}
