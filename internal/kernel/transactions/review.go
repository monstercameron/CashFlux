// SPDX-License-Identifier: MIT

package transactions

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

var tiers = []TierKind{TierSure, TierUnsure, TierOpen, TierTransfer, TierBroken}

// pile is what waits of one payee for the same reason, the newest first.
type pile struct {
	id        string
	payee     string
	suggested *Suggestion
	account   string
	hits      []hit
}

// piles returns what waits in each tier of the review of a view, in the order in which a person goes
// through it.
func (b *books) piles(view View) (map[TierKind][]*pile, error) {
	f, err := b.filterOf(view)
	if err != nil {
		return nil, err
	}
	hits, err := f.find(f.days.has)
	if err != nil {
		return nil, err
	}
	out := map[TierKind][]*pile{}
	known := map[string]*pile{}
	for _, h := range hits {
		tier, err := b.tier(h.Transaction)
		if err != nil {
			return nil, err
		}
		if tier == "" || view.Review == TransfersOnly && tier != TierTransfer {
			continue
		}
		p, err := b.pileOf(tier, h.Transaction)
		if err != nil {
			return nil, err
		}
		if known[p.id] == nil {
			known[p.id] = &p
			out[tier] = append(out[tier], &p)
		}
		known[p.id].hits = append(known[p.id].hits, h)
	}
	for _, list := range out {
		slices.SortStableFunc(list, func(x, y *pile) int {
			return cmp.Or(cmp.Compare(len(y.hits), len(x.hits)), strings.Compare(strings.ToLower(x.payee), strings.ToLower(y.payee)), strings.Compare(x.id, y.id))
		})
	}
	return out, nil
}

// pileOf says what a transaction waits together with. One without a name waits alone, and
// so does what is broken, because each is put right by itself.
func (b *books) pileOf(tier TierKind, t domain.Transaction) (pile, error) {
	p := pile{payee: b.payee(t)}
	key := []string{string(tier), b.shop(t)}
	switch tier {
	case TierSure, TierUnsure:
		var err error
		if p.suggested, err = b.suggest(t); err != nil {
			return pile{}, err
		}
		key = append(key, p.suggested.CategoryID)
	case TierTransfer:
		other := b.unlinked().Maybe[t.ID]
		p.account = b.account[other.AccountID].Name
		key = append(key, other.AccountID)
	case TierBroken:
		if t.IsTransfer() {
			p.payee, p.account = "", b.account[t.TransferAccountID].Name
		}
	default:
		key = append(key, string(flowOf(t)))
	}
	if p.payee == "" || tier == TierBroken {
		key = append(key, t.ID)
	}
	p.id = strings.Join(key, "|")
	return p, nil
}

func (s service) Review(ctx context.Context, view View) (Review, error) {
	return query(ctx, s, func(b *books) (Review, error) { return b.review(view, s.canEdit()) })
}

func (b *books) review(view View, canEdit bool) (Review, error) {
	piles, err := b.piles(view)
	if err != nil {
		return Review{}, err
	}
	out := Review{CanEdit: canEdit, NoCategories: len(b.categories) == 0}
	if out.Choices, err = b.choices(); err != nil {
		return Review{}, err
	}
	for _, kind := range tiers {
		tier := Tier{Kind: kind}
		for _, p := range piles[kind] {
			m, err := b.merchant(kind, p)
			if err != nil {
				return Review{}, err
			}
			tier.Count += len(p.hits)
			tier.Merchants = append(tier.Merchants, m)
			if out.FirstID == "" {
				out.FirstID = p.hits[0].ID
			}
		}
		if tier.Count == 0 {
			continue
		}
		out.Count += tier.Count
		if kind == TierSure || kind == TierUnsure {
			out.Ready += tier.Count
		}
		out.Tiers = append(out.Tiers, tier)
	}
	return out, nil
}

func (b *books) merchant(kind TierKind, p *pile) (Merchant, error) {
	rows := make([]domain.Transaction, len(p.hits))
	for i, h := range p.hits {
		rows[i] = h.Transaction
	}
	refs, err := b.refs(rows)
	if err != nil {
		return Merchant{}, err
	}
	total, err := b.booked(rows)
	if err != nil {
		return Merchant{}, err
	}
	loose, excess, err := unevenBy(rows[0])
	return Merchant{
		ID: p.id, Payee: p.payee, Transactions: refs, Suggested: p.suggested, Account: p.account, Total: total,
		From: dateutil.CalendarDayUTC(rows[len(rows)-1].Date), To: dateutil.CalendarDayUTC(rows[0].Date),
		Unpaired: kind == TierBroken && rows[0].IsTransfer(), Unbalanced: kind == TierBroken && rows[0].HasSplits() && !rows[0].SplitsReconcile(),
		Unfiled: kind == TierBroken && rows[0].HasSplits() && b.lacksCategory(rows[0]),
		Loose:   loose, Excess: excess,
	}, err
}

// booked adds up amounts as they were booked, whatever they count as.
func (b *books) booked(rows []domain.Transaction) (kernel.Total, error) {
	sum, err := kernel.NewSummer(b.r)
	if err != nil {
		return kernel.Total{}, err
	}
	for _, t := range rows {
		if err := sum.Add(t.Amount); err != nil {
			return kernel.Total{}, err
		}
	}
	return sum.Total(), nil
}
