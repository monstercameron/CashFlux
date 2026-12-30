// SPDX-License-Identifier: MIT

package txnclassify

import (
	"slices"
	"sort"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// VisibleTransferSummary identifies one displayed row per visible transfer
// movement and counts transfer legs whose counterpart is outside the view.
// The row indexes let callers convert only the chosen leg into their base
// currency, so FX pairs never add unlike minor units.
type VisibleTransferSummary struct {
	// CountedRows marks the one row whose converted magnitude represents each
	// movement. An orphan leg represents itself.
	CountedRows []bool
	// UnpairedRows is the number of transfer legs without a visible counterpart.
	UnpairedRows int
	// Pairs records the input indexes of proven counterparts. Legacy matches
	// require a unique candidate in both directions; resemblance never breaks ties.
	Pairs []TransferPair
}

// TransferPair identifies the two input rows representing one movement.
type TransferPair struct {
	Outgoing, Incoming int
}

type reciprocalIndexKey struct {
	accountID      string
	positive       bool
	transferTarget string
	currency       string
	magnitude      int64
}

// reciprocal is the key of the other side.
func (k reciprocalIndexKey) reciprocal() reciprocalIndexKey {
	k.accountID, k.transferTarget, k.positive = k.transferTarget, k.accountID, !k.positive
	return k
}

// SummarizeVisibleTransfers pairs grouped rows by identity and legacy rows by
// indexed account, direction, amount, and date. When rates are supplied,
// amounts are compared after conversion into the rate table's base currency.
// Without rates, rows can pair only when their currencies and minor-unit
// magnitudes match. Legacy candidates must be unique in both directions.
// It is O(n log n), with no per-leg scan over the visible set.
func SummarizeVisibleTransfers(txns []domain.Transaction, rateTables ...currency.Rates) VisibleTransferSummary {
	return SummarizeVisibleTransfersWithAccounts(txns, nil, rateTables...)
}

// SummarizeVisibleTransfersWithAccounts also honors each account's fixed booking
// convention, so a positive-owed liability payment can pair two negative rows.
func SummarizeVisibleTransfersWithAccounts(txns []domain.Transaction, accounts []domain.Account, rateTables ...currency.Rates) VisibleTransferSummary {
	p := pairing{txns: txns, inflowSigns: make(map[string]int64, len(accounts)), paired: make([]bool, len(txns))}
	p.summary.CountedRows = make([]bool, len(txns))
	for _, account := range accounts {
		p.inflowSigns[account.ID] = account.InflowSign()
	}
	groups := make(map[string][]int)
	legacy := make(map[reciprocalIndexKey][]int)
	for i, txn := range txns {
		if !txn.IsTransfer() {
			continue
		}
		if txn.TransferGroupID != "" {
			groups[txn.TransferGroupID] = append(groups[txn.TransferGroupID], i)
		} else if key, ok := p.legacyKey(txn, rateTables); ok {
			legacy[key] = append(legacy[key], i)
		}
	}
	for _, rows := range groups {
		if len(rows) == 2 && areLegs(txns[rows[0]], txns[rows[1]]) {
			p.pair(rows[0], rows[1])
		}
	}
	for key, rows := range legacy {
		if key.accountID < key.transferTarget { // each two accounts once
			p.pairLegacy(rows, legacy[key.reciprocal()])
		}
	}
	for i, txn := range txns {
		if txn.IsTransfer() && !p.paired[i] {
			p.summary.CountedRows[i] = true
			p.summary.UnpairedRows++
		}
	}
	slices.SortFunc(p.summary.Pairs, func(a, b TransferPair) int { return a.Outgoing - b.Outgoing })
	return p.summary
}

// areLegs reports whether two rows of a group are the two sides of one movement.
func areLegs(a, b domain.Transaction) bool {
	return a.Amount.Amount != 0 && b.Amount.Amount != 0 && a.AccountID == b.TransferAccountID && b.AccountID == a.TransferAccountID
}

// pairing finds the transfers in rows that are one movement.
type pairing struct {
	txns        []domain.Transaction
	inflowSigns map[string]int64
	paired      []bool
	summary     VisibleTransferSummary
}

func (p *pairing) incoming(txn domain.Transaction) bool {
	return incoming(txn.Amount.Amount, p.inflowSigns[txn.AccountID])
}

// pair records two rows as one movement, which the outgoing one counts for.
func (p *pairing) pair(a, b int) {
	if p.incoming(p.txns[a]) {
		a, b = b, a
	}
	p.paired[a], p.paired[b] = true, true
	p.summary.CountedRows[a] = true
	p.summary.Pairs = append(p.summary.Pairs, TransferPair{Outgoing: a, Incoming: b})
}

// legacyKey is what a row without a group has in common with others like it. A row of nothing, or without an
// exchange rate, has no other side.
func (p *pairing) legacyKey(txn domain.Transaction, rateTables []currency.Rates) (reciprocalIndexKey, bool) {
	amount, code := txn.Amount, txn.Amount.Currency
	if amount.Amount == 0 {
		return reciprocalIndexKey{}, false
	}
	if len(rateTables) > 0 {
		var err error
		if amount, err = rateTables[0].Convert(amount, rateTables[0].Base); err != nil {
			return reciprocalIndexKey{}, false
		}
		code = ""
	}
	magnitude, err := money.Abs(amount.Amount)
	return reciprocalIndexKey{
		accountID: txn.AccountID, positive: p.incoming(txn),
		transferTarget: txn.TransferAccountID, currency: code, magnitude: magnitude,
	}, err == nil
}

// pairLegacy pairs the rows of one key with those of its reciprocal. Only mutual uniqueness proves a pair.
func (p *pairing) pairLegacy(first, second []int) {
	byDate := func(a, b int) int { return p.txns[a].Date.Compare(p.txns[b].Date) }
	slices.SortFunc(first, byDate)
	slices.SortFunc(second, byDate)
	for _, a := range first {
		b, unique := p.onlyOneNear(a, second)
		if !unique {
			continue
		}
		if back, unique := p.onlyOneNear(b, first); unique && back == a {
			p.pair(a, b)
		}
	}
}

// onlyOneNear returns the one candidate that is dated within PairWindow of a row, if there is exactly one.
// Binary searches count them without a quadratic scan on dense transfer days.
func (p *pairing) onlyOneNear(row int, candidates []int) (int, bool) {
	start, end := p.txns[row].Date.Add(-PairWindow), p.txns[row].Date.Add(PairWindow)
	lo := sort.Search(len(candidates), func(i int) bool { return !p.txns[candidates[i]].Date.Before(start) })
	hi := sort.Search(len(candidates), func(i int) bool { return p.txns[candidates[i]].Date.After(end) })
	if hi-lo != 1 {
		return 0, false
	}
	return candidates[lo], true
}
