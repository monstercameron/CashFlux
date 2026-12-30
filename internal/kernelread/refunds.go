// SPDX-License-Identifier: MIT

package kernelread

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/txnlinks"
)

func refundPairIDs(links []domain.TxnLink) map[string]bool {
	var need map[string]bool
	for _, link := range links {
		if link.Kind != domain.TxnLinkRefundPair {
			continue
		}
		for _, id := range link.TxnIDs {
			if need == nil {
				need = make(map[string]bool, 16)
			}
			need[id] = true
		}
	}
	return need
}

// Counter builds a counted.Counter as of today using only transactions named by refund pairs.
func Counter(all []domain.Transaction, links []domain.TxnLink, rates currency.Rates, today time.Time) counted.Counter {
	need := refundPairIDs(links)
	var linked []domain.Transaction
	if len(need) > 0 {
		linked = make([]domain.Transaction, 0, len(need))
		for i := range all {
			if need[all[i].ID] {
				linked = append(linked, all[i])
			}
		}
	}
	return counted.NewAsOf(linked, links, rates, today)
}

// ReadCounter reads links, settings and only the transactions named by refund pairs from r,
// returning a counted.Counter as of today.
func ReadCounter(r kernel.Reader, today time.Time) (counted.Counter, error) {
	links, err := kernel.List(r, kernel.TxnLinks)
	if err != nil {
		return counted.Counter{}, err
	}
	settings, err := kernel.Settings(r)
	if err != nil {
		return counted.Counter{}, err
	}
	need := refundPairIDs(links)
	var linked []domain.Transaction
	if len(need) > 0 {
		linked = make([]domain.Transaction, 0, len(need))
		if err := kernel.Each(r, kernel.Transactions, func(t domain.Transaction) error {
			if need[t.ID] {
				linked = append(linked, t)
			}
			return nil
		}); err != nil {
			return counted.Counter{}, err
		}
	}
	return counted.NewAsOf(linked, links, Rates(settings), today), nil
}

// RefundBack returns what the refund of a link takes off its purchase, beside the other refunds of the two payments.
// links are all of the household.
func RefundBack(r kernel.Reader, link domain.TxnLink, links []domain.TxnLink) (money.Money, error) {
	beside := slices.DeleteFunc(slices.Clone(links), func(l domain.TxnLink) bool { return !slices.ContainsFunc(link.TxnIDs, l.HasTxn) })
	byID, err := refundRows(r, beside)
	if err != nil {
		return money.Money{}, err
	}
	for _, back := range txnlinks.Refunds(byID, beside) {
		if back.Link.ID == link.ID {
			return back.Net, nil
		}
	}
	return money.Zero(byID[link.Primary()].Amount.Currency), nil
}

// WorkedOutRefunds returns links without the amounts of refunds that are only what the payments in r say anyway, and
// the ids of those that had one. See txnlinks.WorkedOut.
func WorkedOutRefunds(r kernel.Reader, links []domain.TxnLink) (out []domain.TxnLink, freed []string, err error) {
	out = slices.Clone(links)
	kept := func(l domain.TxnLink) bool { return l.Kind == domain.TxnLinkRefundPair && l.Amount.Amount != 0 }
	if !slices.ContainsFunc(links, kept) {
		return out, nil, nil
	}
	byID, err := refundRows(r, links)
	if err != nil {
		return nil, nil, err
	}
	for i, link := range out {
		if kept(link) {
			if free, ok := txnlinks.WorkedOut(link, byID, links); ok {
				out[i], freed = free, append(freed, link.ID)
			}
		}
	}
	return out, freed, nil
}

// refundRows returns the payments that links of refunds name.
func refundRows(r kernel.Reader, links []domain.TxnLink) (map[string]domain.Transaction, error) {
	byID := map[string]domain.Transaction{}
	for _, link := range links {
		if link.Kind != domain.TxnLinkRefundPair {
			continue
		}
		for _, id := range link.TxnIDs {
			t, ok, err := kernel.Get(r, kernel.Transactions, id)
			if err != nil {
				return nil, err
			}
			if ok {
				byID[id] = t
			}
		}
	}
	return byID, nil
}
