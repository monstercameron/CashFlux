// SPDX-License-Identifier: MIT

package contradict

import (
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// transferIndex narrows the ledger to the rows transferpair could possibly pair
// with a given leg, so checking every transfer is no longer a full ledger scan
// per leg (quadratic on a large household).
//
// Each pool keeps the ledger's order. transferpair applies its own filters to
// whatever it is handed and breaks ties by order, so handing it the subset that
// contains every row it would accept gives exactly the answer the whole ledger
// gives.
type transferIndex struct {
	txns []domain.Transaction
	// declared holds the transfer rows by (account, transfer account): the only
	// rows transferpair.Declared accepts for a leg are on the leg's transfer
	// account and point back at the leg's account.
	declared map[accountPair][]domain.Transaction
	// groups holds every row with a transfer group by that group: the only rows
	// transferpair.For considers for a grouped leg.
	groups map[string][]domain.Transaction
	// magnitudes holds every nonzero row by currency and magnitude: the only
	// rows transferpair.For can find physically pairable with an ungrouped leg.
	// Built on first use, since most ledgers never need it.
	magnitudes map[magnitudeKey][]domain.Transaction
}

// accountPair is a row's account and the account it transfers to.
type accountPair struct{ account, transfer string }

// magnitudeKey is a row's currency and absolute amount.
type magnitudeKey struct {
	currency string
	minor    int64
}

func newTransferIndex(txns []domain.Transaction) *transferIndex {
	idx := &transferIndex{txns: txns, declared: map[accountPair][]domain.Transaction{}, groups: map[string][]domain.Transaction{}}
	for _, t := range txns {
		if t.IsTransfer() {
			key := accountPair{account: t.AccountID, transfer: t.TransferAccountID}
			idx.declared[key] = append(idx.declared[key], t)
		}
		if t.TransferGroupID != "" {
			idx.groups[t.TransferGroupID] = append(idx.groups[t.TransferGroupID], t)
		}
	}
	return idx
}

// declaredPool is every row transferpair.Declared could accept for leg.
func (idx *transferIndex) declaredPool(leg domain.Transaction) []domain.Transaction {
	return idx.declared[accountPair{account: leg.TransferAccountID, transfer: leg.AccountID}]
}

// matchPool is every row transferpair.For could pair with leg.
func (idx *transferIndex) matchPool(leg domain.Transaction) []domain.Transaction {
	if leg.TransferGroupID != "" {
		return idx.groups[leg.TransferGroupID]
	}
	key, ok := magnitudeOf(leg)
	if !ok {
		return nil // For pairs nothing with a zero or unrepresentable amount
	}
	if idx.magnitudes == nil {
		idx.magnitudes = map[magnitudeKey][]domain.Transaction{}
		for _, t := range idx.txns {
			if k, ok := magnitudeOf(t); ok {
				idx.magnitudes[k] = append(idx.magnitudes[k], t)
			}
		}
	}
	return idx.magnitudes[key]
}

// magnitudeOf is a row's currency and absolute amount, or false for a zero
// amount or one whose absolute value overflows.
func magnitudeOf(t domain.Transaction) (magnitudeKey, bool) {
	if t.Amount.Amount == 0 {
		return magnitudeKey{}, false
	}
	mag, err := money.Abs(t.Amount.Amount)
	if err != nil {
		return magnitudeKey{}, false
	}
	return magnitudeKey{currency: t.Amount.Currency, minor: mag}, true
}
