// SPDX-License-Identifier: MIT

package goalbook

import (
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// ledgerOf finds transactions with the refunds linked to them, as they are now or were before the command
// that runs.
func ledgerOf(r kernel.Reader, before bool) (*goals.Ledger, error) {
	all, err := kernel.List(r, kernel.TxnLinks)
	if err != nil {
		return nil, err
	}
	var then map[string]*domain.Transaction // what the command changed, as it was; nil for new ones
	if tx, ok := r.(*kernel.Tx); ok && before {
		if all, err = asBefore(tx, kernel.TxnLinks, all); err != nil {
			return nil, err
		}
		changes, err := kernel.Deltas(tx, kernel.Transactions)
		if err != nil {
			return nil, err
		}
		then = make(map[string]*domain.Transaction, len(changes))
		for _, change := range changes {
			then[change.ID] = change.Before
		}
	}
	return ledgerWith(r, all, then), nil
}

// ledgerWith is the ledger of these links, in which some transactions are others, or nil when they are gone.
func ledgerWith(r kernel.Reader, links []domain.TxnLink, others map[string]*domain.Transaction) *goals.Ledger {
	return goals.NewLedger(links, func(id string) (*domain.Transaction, error) {
		if t, other := others[id]; other {
			return t, nil
		}
		t, ok, err := kernel.Get(r, kernel.Transactions, id)
		if err != nil || !ok {
			return nil, err
		}
		return &t, nil
	})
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
func compare(ids []string, then, now *goals.Ledger) ([]goals.TransactionChange, error) {
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		seen[id] = true
	}
	for _, id := range slices.Clone(ids) {
		for _, l := range []*goals.Ledger{then, now} {
			if !l.Linked(id) {
				continue
			}
			_, refunds, err := l.Booked(id)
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
		if out[i].Before, out[i].RefundsBefore, err = then.Booked(id); err != nil {
			return nil, err
		}
		if out[i].After, out[i].RefundsAfter, err = now.Booked(id); err != nil {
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
