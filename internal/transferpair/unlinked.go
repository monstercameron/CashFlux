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
	for _, t := range all {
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
	var some []domain.Transaction
	for _, t := range all {
		if sizes[t.Amount.Abs()] {
			some = append(some, t)
		}
	}
	return FindUnlinked(some, sides, accounts).Orphans
}

// FindUnlinked compares all transactions of the household that have no linked other side. Only equal
// amounts can belong together, so each amount is looked at by itself.
func FindUnlinked(all []domain.Transaction, sides Sides, accounts []domain.Account) Unlinked {
	out := Unlinked{Orphans: map[string]bool{}, Maybe: map[string]domain.Transaction{}}
	same := map[money.Money][]domain.Transaction{}
	for _, t := range all {
		if t.IsBalanceCheckpoint() || t.Amount.IsZero() {
			continue
		}
		if _, linked := sides.Of(t.ID); !linked {
			size := t.Amount.Abs()
			same[size] = append(same[size], t)
		}
	}
	for _, rows := range same {
		if len(rows) == 1 {
			if rows[0].IsTransfer() {
				out.Orphans[rows[0].ID] = true
			}
			continue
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
