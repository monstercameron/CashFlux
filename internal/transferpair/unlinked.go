// SPDX-License-Identifier: MIT

package transferpair

import (
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Unlinked is what the transactions that are not linked look like next to each other.
type Unlinked struct {
	// Orphans are transfers without their other side, by id.
	Orphans map[string]bool
	// Maybe has the likely other side of payments that are not marked as a transfer, by the id of
	// the side the money left.
	Maybe map[string]domain.Transaction
}

// Orphans returns only the transfers without their other side, as FindUnlinked does. In most households
// every transfer is linked, and then nothing is compared.
func Orphans(all []domain.Transaction, sides Sides, accounts []domain.Account) map[string]bool {
	sizes := map[money.Money]bool{}
	for i := range all {
		t := &all[i]
		if !t.IsTransfer() {
			continue
		}
		if _, linked := sides.Of(t.ID); !linked {
			sizes[t.Amount.Abs()] = true
		}
	}
	if len(sizes) == 0 {
		return nil
	}
	return UnlinkedOf(sizes, all, sides, accounts).Orphans
}

// UnlinkedOf returns what FindUnlinked finds among the transactions of some amounts, given without
// their signs. The other amounts cannot change it, because only equal ones belong together.
func UnlinkedOf(sizes map[money.Money]bool, all []domain.Transaction, sides Sides, accounts []domain.Account) Unlinked {
	var some []domain.Transaction
	for i := range all {
		if sizes[all[i].Amount.Abs()] {
			some = append(some, all[i])
		}
	}
	return FindUnlinked(some, sides, accounts)
}

// FindUnlinked compares all transactions of the household that have no linked other side. Only equal
// amounts can belong together, so each amount is looked at by itself.
func FindUnlinked(all []domain.Transaction, sides Sides, accounts []domain.Account) Unlinked {
	out := Unlinked{Orphans: map[string]bool{}, Maybe: map[string]domain.Transaction{}}
	same := map[money.Money][]int{}
	for i := range all {
		t := &all[i]
		if t.IsBalanceCheckpoint() || t.Amount.IsZero() {
			continue
		}
		if _, linked := sides.Of(t.ID); !linked {
			size := t.Amount.Abs()
			same[size] = append(same[size], i)
		}
	}
	for _, idxs := range same {
		if len(idxs) == 1 {
			if all[idxs[0]].IsTransfer() {
				out.Orphans[all[idxs[0]].ID] = true
			}
			continue
		}
		// Quick reject buckets that cannot form any pair: all rows on one account,
		// or no flagged transfer and all rows moving the same direction.
		firstAcc := all[idxs[0]].AccountID
		firstIn := isIncoming(&all[idxs[0]], accounts)
		hasTransfer, multiAcc, bothDirs := all[idxs[0]].IsTransfer(), false, false
		for _, idx := range idxs[1:] {
			t := &all[idx]
			if t.IsTransfer() {
				hasTransfer = true
			}
			if t.AccountID != firstAcc {
				multiAcc = true
			}
			if isIncoming(t, accounts) != firstIn {
				bothDirs = true
			}
			if multiAcc && (hasTransfer || bothDirs) {
				break
			}
		}
		if !multiAcc || (!hasTransfer && !bothDirs) {
			if hasTransfer {
				for _, idx := range idxs {
					if all[idx].IsTransfer() {
						out.Orphans[all[idx].ID] = true
					}
				}
			}
			continue
		}
		rows := make([]domain.Transaction, len(idxs))
		for i, idx := range idxs {
			rows[i] = all[idx]
		}
		report := Build(rows, accounts)
		for _, item := range report.Items {
			switch {
			case item.Kind == KindOrphan:
				out.Orphans[item.Leg.ID] = true
			case item.Kind == KindUnflagged && !item.Partner.IsTransfer():
				out.Maybe[item.Leg.ID] = item.Partner
			}
		}
		for _, match := range report.VerifiedUnflagged {
			if !match.Partner.IsTransfer() {
				out.Maybe[match.Leg.ID] = match.Partner
			}
		}
	}
	return out
}
