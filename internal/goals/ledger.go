// SPDX-License-Identifier: MIT

package goals

import "github.com/monstercameron/CashFlux/internal/domain"

// Ledger finds transactions with the refunds linked to them.
type Ledger struct {
	find  func(id string) (*domain.Transaction, error)
	links []domain.TxnLink
	of    map[string][]int // transaction -> its links of refunds
}

// NewLedger returns the ledger of these links. find returns a transaction, or nil when there is none.
func NewLedger(links []domain.TxnLink, find func(id string) (*domain.Transaction, error)) *Ledger {
	l := &Ledger{find: find, of: map[string][]int{}}
	for _, link := range links {
		if link.Kind != domain.TxnLinkRefundPair || len(link.TxnIDs) != 2 {
			continue
		}
		for _, id := range link.TxnIDs {
			l.of[id] = append(l.of[id], len(l.links))
		}
		l.links = append(l.links, link)
	}
	return l
}

// Linked reports whether a transaction has a refund or is one.
func (l *Ledger) Linked(id string) bool { return len(l.of[id]) > 0 }

// Booked returns a transaction with every refund link it hangs together with: one refund can be for
// several purchases, and then what is left of it counts.
func (l *Ledger) Booked(id string) (*domain.Transaction, Refunds, error) {
	found, err := l.find(id)
	if err != nil || found == nil {
		return nil, Refunds{}, err
	}
	var out Refunds
	if !l.Linked(id) {
		return found, out, nil
	}
	seen, taken := map[string]bool{id: true}, map[int]bool{}
	for next := []string{id}; len(next) > 0; next = next[1:] {
		t, err := l.find(next[0])
		if err != nil {
			return nil, Refunds{}, err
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
