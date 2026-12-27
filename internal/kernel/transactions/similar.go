// SPDX-License-Identifier: MIT

package transactions

import (
	"slices"
	"time"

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

type similarCandidate struct {
	id   string
	date time.Time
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
	var here, alike []similarCandidate
	shop := b.shop(t)
	if err := b.eachTxn(func(other domain.Transaction) error {
		if other.ID == t.ID || other.Date.After(t.Date) || flowOf(other) != flow || other.IsBalanceCheckpoint() {
			return nil
		}
		if shop != "" && b.shop(other) == shop {
			here = append(here, similarCandidate{id: other.ID, date: other.Date})
			return nil
		}
		if len(here) > 0 || t.CategoryID == "" || other.CategoryID != t.CategoryID || other.Amount.Currency != t.Amount.Currency || other.HasSplits() {
			return nil
		}
		amount, err := other.Amount.AbsChecked()
		if err != nil {
			return err
		}
		if apart := amount.Amount - size.Amount; max(apart, -apart) <= size.Amount/4 {
			alike = append(alike, similarCandidate{id: other.ID, date: other.Date})
		}
		return nil
	}); err != nil {
		return nil, err
	}
	out, found := Similar{ByShop: len(here) > 0}, here
	if !out.ByShop {
		found = alike
	}
	slices.SortStableFunc(found, func(x, y similarCandidate) int { return y.date.Compare(x.date) })
	found = found[:min(len(found), mostSimilar)]
	ids := make([]string, len(found))
	for i, c := range found {
		ids[i] = c.id
	}
	if err := b.prefetchRefs(ids); err != nil {
		return nil, err
	}
	for _, c := range found {
		other, ok := b.txnByID(c.id)
		if !ok {
			continue
		}
		row, err := b.rowOf(other)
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
