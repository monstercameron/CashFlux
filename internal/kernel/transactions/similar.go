// SPDX-License-Identifier: MIT

package transactions

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// mostSimilar is how many earlier payments are shown beside one.
const mostSimilar = 5

// Similar are earlier payments to compare one with.
type Similar struct {
	// ByShop says that they were at the same payee. The others have the same category and differ by a quarter
	// of the amount at most.
	ByShop bool
	// Rows are the last five up to its day, the latest first.
	Rows []Row
}

// similar returns the payments to compare one with, or nil when there are none: those at the same payee, and
// without any those that have its category and cost about the same.
func (b *books) similar(t domain.Transaction) (*Similar, error) {
	flow := flowOf(t)
	if t.IsTransfer() || t.IsBalanceCheckpoint() || flow != In && flow != Out {
		return nil, nil
	}
	size, err := t.Amount.AbsChecked()
	if err != nil {
		return nil, err
	}
	// Places in b.all: a payment is large, and most of these are only compared.
	var here, alike []int
	shop := b.shop(t)
	for i := range b.all {
		other := &b.all[i]
		if other.ID == t.ID || other.Date.After(t.Date) || flowOf(*other) != flow || other.IsBalanceCheckpoint() {
			continue
		}
		if shop != "" && b.shop(*other) == shop {
			here = append(here, i)
			continue
		}
		if t.CategoryID == "" || other.CategoryID != t.CategoryID || other.Amount.Currency != t.Amount.Currency || other.HasSplits() {
			continue
		}
		amount, err := other.Amount.AbsChecked()
		if err != nil {
			return nil, err
		}
		if apart := amount.Amount - size.Amount; max(apart, -apart) <= size.Amount/4 {
			alike = append(alike, i)
		}
	}
	out, found := Similar{ByShop: len(here) > 0}, here
	if !out.ByShop {
		found = alike
	}
	slices.SortStableFunc(found, func(x, y int) int { return b.all[y].Date.Compare(b.all[x].Date) })
	found = found[:min(len(found), mostSimilar)]
	ids := make([]string, len(found))
	for i, at := range found {
		ids[i] = b.all[at].ID
	}
	if err := b.prefetchRefs(ids); err != nil {
		return nil, err
	}
	for _, at := range found {
		row, err := b.rowOf(b.all[at])
		if err != nil {
			return nil, err
		}
		out.Rows = append(out.Rows, row)
	}
	if len(out.Rows) == 0 {
		return nil, nil
	}
	return &out, nil
}
