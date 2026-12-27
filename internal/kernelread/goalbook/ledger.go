// SPDX-License-Identifier: MIT

package goalbook

import (
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// ledger finds transactions with the refunds linked to them, as they are now or were before the command
// that runs.
type ledger struct {
	r     kernel.Reader
	then  map[string]*domain.Transaction // what the command changed, as it was; nil for new ones
	links []domain.TxnLink
	of    map[string][]int // transaction -> its links of refunds
}

func ledgerOf(r kernel.Reader, before bool) (*ledger, error) {
	l := &ledger{r: r, of: map[string][]int{}}
	all, err := kernel.List(r, kernel.TxnLinks)
	if err != nil {
		return nil, err
	}
	if tx, ok := r.(*kernel.Tx); ok && before {
		if all, err = asBefore(tx, kernel.TxnLinks, all); err != nil {
			return nil, err
		}
		changes, err := kernel.Deltas(tx, kernel.Transactions)
		if err != nil {
			return nil, err
		}
		l.then = make(map[string]*domain.Transaction, len(changes))
		for _, change := range changes {
			l.then[change.ID] = change.Before
		}
	}
	l.keep(all)
	return l, nil
}

// keep keeps the links of refunds.
func (l *ledger) keep(links []domain.TxnLink) {
	for _, link := range links {
		if link.Kind != domain.TxnLinkRefundPair || len(link.TxnIDs) != 2 {
			continue
		}
		for _, id := range link.TxnIDs {
			l.of[id] = append(l.of[id], len(l.links))
		}
		l.links = append(l.links, link)
	}
}

func (l *ledger) transaction(id string) (*domain.Transaction, error) {
	if t, changed := l.then[id]; changed {
		return t, nil
	}
	t, ok, err := kernel.Get(l.r, kernel.Transactions, id)
	if err != nil || !ok {
		return nil, err
	}
	return &t, nil
}

// booked returns a transaction with every refund link it hangs together with: one refund can be for
// several purchases, and then what is left of it counts.
func (l *ledger) booked(id string) (*domain.Transaction, goals.Refunds, error) {
	found, err := l.transaction(id)
	if err != nil || found == nil {
		return nil, goals.Refunds{}, err
	}
	var out goals.Refunds
	if len(l.of[id]) == 0 {
		return found, out, nil
	}
	seen, taken := map[string]bool{id: true}, map[int]bool{}
	for next := []string{id}; len(next) > 0; next = next[1:] {
		t, err := l.transaction(next[0])
		if err != nil {
			return nil, goals.Refunds{}, err
		}
		if t == nil {
			continue
		}
		out.Transactions = append(out.Transactions, *t)
		for _, i := range l.of[t.ID] {
			taken[i] = true
			for _, other := range l.links[i].TxnIDs {
				if !seen[other] {
					seen[other], next = true, append(next, other)
				}
			}
		}
	}
	for i, link := range l.links { // in their order, which decides who gets what is left
		if taken[i] {
			out.Links = append(out.Links, link)
		}
	}
	return found, out, nil
}

// changed returns the transactions that a command changed, and the purchases whose refunds it changed.
func changed(tx *kernel.Tx) ([]goals.TransactionChange, error) {
	deltas, err := kernel.Deltas(tx, kernel.Transactions)
	if err != nil {
		return nil, err
	}
	links, err := kernel.Deltas(tx, kernel.TxnLinks)
	if err != nil || len(deltas) == 0 && len(links) == 0 {
		return nil, err
	}
	then, err := ledgerOf(tx, true)
	if err != nil {
		return nil, err
	}
	now, err := ledgerOf(tx, false)
	if err != nil {
		return nil, err
	}
	ids, seen := make([]string, 0, len(deltas)), make(map[string]bool, len(deltas))
	add := func(id string) {
		if !seen[id] {
			ids, seen[id] = append(ids, id), true
		}
	}
	for _, delta := range deltas {
		add(delta.ID)
	}
	for _, link := range links {
		for _, side := range []*domain.TxnLink{link.Before, link.After} {
			if side != nil && side.Kind == domain.TxnLinkRefundPair {
				for _, id := range side.TxnIDs {
					add(id)
				}
			}
		}
	}
	return compare(ids, then, now)
}

// compare returns the transactions with these ids, and every purchase whose refunds hang together with
// one of them, as they were and as they are.
func compare(ids []string, then, now *ledger) ([]goals.TransactionChange, error) {
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		seen[id] = true
	}
	for _, id := range slices.Clone(ids) {
		for _, l := range []*ledger{then, now} {
			if len(l.of[id]) == 0 {
				continue
			}
			_, refunds, err := l.booked(id)
			if err != nil {
				return nil, err
			}
			for _, t := range refunds.Transactions {
				if !seen[t.ID] {
					ids, seen[t.ID] = append(ids, t.ID), true
				}
			}
		}
	}
	var err error
	out := make([]goals.TransactionChange, len(ids))
	for i, id := range ids {
		if out[i].Before, out[i].RefundsBefore, err = then.booked(id); err != nil {
			return nil, err
		}
		if out[i].After, out[i].RefundsAfter, err = now.booked(id); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// asBefore returns the records of a collection as they were before the command.
func asBefore[T any](tx *kernel.Tx, c kernel.Collection[T], now []T) ([]T, error) {
	changes, err := kernel.Deltas(tx, c)
	if err != nil || len(changes) == 0 {
		return now, err
	}
	was := make(map[string]*T, len(changes))
	for _, change := range changes {
		was[change.ID] = change.Before
	}
	out := make([]T, 0, len(now)+len(changes))
	for _, record := range now {
		if _, touched := was[c.ID(record)]; !touched {
			out = append(out, record)
		}
	}
	for _, change := range changes {
		if change.Before != nil {
			out = append(out, *change.Before)
		}
	}
	// Records are read in the order of their ids, and that decides what an earlier link leaves for a later one.
	slices.SortFunc(out, func(a, b T) int { return strings.Compare(c.ID(a), c.ID(b)) })
	return out, nil
}
