// SPDX-License-Identifier: MIT

package txnclassify

import (
	"github.com/monstercameron/CashFlux/internal/domain"
)

// LinkReciprocalTransferPairs assigns a shared TransferGroupID to any
// ungrouped transfer leg in rows that has a unique, exact, opposite-direction
// classified counterpart in either rows or existing.
//
// No new transactions are created. Existing counterparts whose TransferGroupID
// is populated are appended to the returned slice so the caller can persist
// both sides in one atomic commit.
func LinkReciprocalTransferPairs(rows, existing []domain.Transaction, accounts []domain.Account, newID func() string) []domain.Transaction {
	if len(rows) == 0 || newID == nil {
		return rows
	}
	out := make([]domain.Transaction, len(rows))
	copy(out, rows)

	inRows := make(map[string]int, len(out))
	for i, r := range out {
		inRows[r.ID] = i
	}
	existingByID := make(map[string]domain.Transaction, len(existing))
	for _, tx := range existing {
		existingByID[tx.ID] = tx
	}
	// Extra existing rows updated with a TransferGroupID during this pass.
	updatedExisting := make(map[string]domain.Transaction)

	for i := range out {
		r := out[i]
		if !r.IsTransfer() || r.TransferGroupID != "" || r.AccountID == "" || r.TransferAccountID == "" {
			continue
		}
		// Build the ungrouped classified candidate pool on the reciprocal side.
		var candidates []domain.Transaction
		for j, other := range out {
			if j == i || !other.IsTransfer() || other.TransferGroupID != "" {
				continue
			}
			if other.AccountID == r.TransferAccountID && other.TransferAccountID == r.AccountID {
				candidates = append(candidates, other)
			}
		}
		for _, other := range existing {
			if _, overshadowed := inRows[other.ID]; overshadowed {
				continue
			}
			if cur, ok := updatedExisting[other.ID]; ok {
				other = cur
			}
			if !other.IsTransfer() || other.TransferGroupID != "" {
				continue
			}
			if other.AccountID == r.TransferAccountID && other.TransferAccountID == r.AccountID {
				candidates = append(candidates, other)
			}
		}
		if len(candidates) == 0 {
			continue
		}
		match, ok := FindReciprocal(r, r.TransferAccountID, candidates, accounts...)
		if !ok || !match.Exact || AmbiguousLeg(r, r.TransferAccountID, candidates, accounts...) {
			continue
		}
		gid := newID()
		out[i].TransferGroupID = gid
		if idx, ok := inRows[match.Txn.ID]; ok {
			out[idx].TransferGroupID = gid
		} else if ex, ok := existingByID[match.Txn.ID]; ok {
			ex.TransferGroupID = gid
			updatedExisting[ex.ID] = ex
		}
	}
	for _, ex := range existing {
		if updated, ok := updatedExisting[ex.ID]; ok {
			out = append(out, updated)
		}
	}
	return out
}
