// SPDX-License-Identifier: MIT

package txnlinks

import (
	"cmp"
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// How much a refund counts for is worked out from the two payments each time: the smaller of the two, and not more
// than earlier refunds have left of the purchase. So it is right again as soon as one of them is corrected. Only an
// amount that a person typed is kept in the link. formal/lean/CashFlux/Splits.lean has the sums.

// Refund is a link of a refund with its two payments and what it takes off the purchase.
type Refund struct {
	Link             domain.TxnLink
	Purchase, Refund domain.Transaction
	Net              money.Money
}

// Refunds returns the links of refunds that take something off a purchase, in the order in which they were made. byID
// has the payments that the links name; a link with one that is missing takes nothing off.
func Refunds(byID map[string]domain.Transaction, links []domain.TxnLink) []Refund {
	return refunds(byID, links, func(domain.Transaction, domain.Transaction) bool { return true })
}

// refunds is Refunds of the links that counts lets pass. The others take no room.
func refunds(byID map[string]domain.Transaction, links []domain.TxnLink, counts func(purchase, refund domain.Transaction) bool) []Refund {
	var out []Refund
	for _, l := range links {
		if l.Kind != domain.TxnLinkRefundPair || len(l.TxnIDs) != 2 {
			continue
		}
		purchase, bought := byID[l.TxnIDs[0]]
		refund, came := byID[l.TxnIDs[1]]
		if bought && came && counts(purchase, refund) {
			out = append(out, Refund{Link: l, Purchase: purchase, Refund: refund, Net: RefundNet(l, purchase, refund)})
		}
	}
	slices.SortStableFunc(out, func(a, b Refund) int {
		return cmp.Or(a.Link.CreatedAt.Compare(b.Link.CreatedAt), a.Refund.Date.Compare(b.Refund.Date), cmp.Compare(a.Link.ID, b.Link.ID))
	})
	used := make(map[string]int64, 2*len(out))
	for i := range out {
		r := &out[i]
		room := min(abs(r.Purchase.Amount.Amount)-used[r.Purchase.ID], abs(r.Refund.Amount.Amount)-used[r.Refund.ID])
		r.Net.Amount = max(0, min(r.Net.Amount, room))
		used[r.Purchase.ID] += r.Net.Amount
		used[r.Refund.ID] += r.Net.Amount
	}
	return slices.DeleteFunc(out, func(r Refund) bool { return r.Net.Amount == 0 })
}

// WorkedOut returns link without its amount when that is only what the payments say anyway, and reports whether it was.
// Earlier versions kept it in the link; one that a person typed is another one, or makes no difference yet.
func WorkedOut(link domain.TxnLink, byID map[string]domain.Transaction, links []domain.TxnLink) (domain.TxnLink, bool) {
	if link.Kind != domain.TxnLinkRefundPair || link.Amount.Amount == 0 {
		return link, false
	}
	free := link
	free.Amount = money.Money{}
	all := slices.Clone(links)
	for i := range all {
		if all[i].ID == link.ID {
			all[i] = free
		}
	}
	for _, r := range Refunds(byID, all) {
		if r.Link.ID == link.ID && r.Net == link.Amount {
			return free, true
		}
	}
	return link, false
}

func indexed(txns []domain.Transaction) map[string]domain.Transaction {
	byID := make(map[string]domain.Transaction, len(txns)+1)
	for _, t := range txns {
		byID[t.ID] = t
	}
	return byID
}
