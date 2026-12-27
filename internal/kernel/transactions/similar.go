// SPDX-License-Identifier: MIT

package transactions

import (
	"slices"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/payeealias"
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

type shopFlow struct {
	shop string
	flow Flow
}

type similarCandidate struct {
	id   string
	date time.Time
}

type shopLookup func(key shopFlow, selfID string, upTo time.Time, limit int) []similarCandidate

func (b *books) shopsOf() (shopLookup, error) {
	if b.shops != nil {
		return b.shops, nil
	}
	lookup, err := kernel.Cached(b.r, "transactions.shops", "", shopsDeps, nil, b.buildShops)
	if err != nil {
		return nil, err
	}
	b.shops = lookup
	return lookup, nil
}

func (b *books) buildShops() (shopLookup, error) {
	aliases, err := kernel.List(b.r, kernel.PayeeAliases)
	if err != nil {
		return nil, err
	}
	own := &books{r: b.r, now: b.now, today: b.today, names: payeealias.NewResolver(aliases)}
	byShop := map[shopFlow][]similarCandidate{}
	if err := kernel.Each(b.r, kernel.Transactions, func(other domain.Transaction) error {
		flow := flowOf(other)
		if other.IsTransfer() || other.IsBalanceCheckpoint() || flow != In && flow != Out {
			return nil
		}
		shop := own.shop(other)
		if shop == "" {
			return nil
		}
		key := shopFlow{shop: shop, flow: flow}
		byShop[key] = append(byShop[key], similarCandidate{id: other.ID, date: other.Date})
		return nil
	}); err != nil {
		return nil, err
	}
	var mu sync.Mutex
	sorted := make(map[shopFlow]bool)
	return func(key shopFlow, selfID string, upTo time.Time, limit int) []similarCandidate {
		list := byShop[key]
		if len(list) == 0 {
			return nil
		}
		mu.Lock()
		if !sorted[key] {
			slices.SortStableFunc(list, func(x, y similarCandidate) int { return y.date.Compare(x.date) })
			sorted[key] = true
		}
		mu.Unlock()
		out := make([]similarCandidate, 0, min(len(list), limit))
		for _, c := range list {
			if c.id == selfID || c.date.After(upTo) {
				continue
			}
			out = append(out, c)
			if len(out) == limit {
				break
			}
		}
		return out
	}, nil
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
	var found []similarCandidate
	byShop := false
	if shop := b.shop(t); shop != "" {
		shops, err := b.shopsOf()
		if err != nil {
			return nil, err
		}
		found = shops(shopFlow{shop: shop, flow: flow}, t.ID, t.Date, mostSimilar)
		byShop = len(found) > 0
	}
	if !byShop && t.CategoryID != "" {
		if err := b.eachTxn(func(other *domain.Transaction) error {
			if other.ID == t.ID || other.Date.After(t.Date) || flowOf(*other) != flow || other.IsBalanceCheckpoint() ||
				other.CategoryID != t.CategoryID || other.Amount.Currency != t.Amount.Currency || other.HasSplits() {
				return nil
			}
			amount, err := other.Amount.AbsChecked()
			if err != nil {
				return err
			}
			if apart := amount.Amount - size.Amount; max(apart, -apart) <= size.Amount/4 {
				found = append(found, similarCandidate{id: other.ID, date: other.Date})
			}
			return nil
		}); err != nil {
			return nil, err
		}
		slices.SortStableFunc(found, func(x, y similarCandidate) int { return y.date.Compare(x.date) })
		found = found[:min(len(found), mostSimilar)]
	}
	if len(found) == 0 {
		return nil, nil
	}
	ids := make([]string, len(found))
	for i, c := range found {
		ids[i] = c.id
	}
	if err := b.prefetchRefs(ids); err != nil {
		return nil, err
	}
	out := Similar{ByShop: byShop}
	for _, c := range found {
		other, ok, err := b.txnByID(c.id)
		if err != nil {
			return nil, err
		}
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
