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

var tiers = []TierKind{TierSure, TierUnsure, TierCheck, TierOpen, TierTransfer, TierBroken}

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
	f.showCorrections = true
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

// waitingIDs returns the ids of every transaction currently waiting in the review queue of view,
// in tier and pile order.
func (b *books) waitingIDs(view View) ([]string, error) {
	piles, err := b.piles(view)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, kind := range tiers {
		for _, p := range piles[kind] {
			for _, h := range p.hits {
				out = append(out, h.ID)
			}
		}
	}
	return out, nil
}

// placeOrder orders waiting transactions deterministically by tier, payee, and pile id so
// stepping through "One at a time" does not reshuffle when one pile shrinks.
func (b *books) placeOrder(piles map[TierKind][]*pile) []string {
	var order []string
	for _, kind := range tiers {
		sorted := slices.Clone(piles[kind])
		slices.SortStableFunc(sorted, func(x, y *pile) int {
			return cmp.Or(strings.Compare(strings.ToLower(x.payee), strings.ToLower(y.payee)), strings.Compare(x.id, y.id))
		})
		for _, p := range sorted {
			for _, h := range p.hits {
				if h.TakesCategory() { // a transfer without its other side has its own drawer
					order = append(order, h.ID)
				}
			}
		}
	}
	return order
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
		unlinked, err := b.unlinked()
		if err != nil {
			return pile{}, err
		}
		other := unlinked.Maybe[t.ID]
		p.account = b.account[other.AccountID].Name
		key = append(key, other.AccountID)
	case TierBroken:
		if t.IsTransfer() {
			p.payee, p.account = "", b.account[t.TransferAccountID].Name
		}
	default:
		cat := b.categoryInUse(t.CategoryID)
		key = append(key, string(flowOf(t)), cat)
		if cat != "" && !t.HasSplits() {
			times, err := b.times(t)
			if err != nil {
				return pile{}, err
			}
			if times >= 2 {
				key = append(key, t.ID)
			}
		}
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
	var flat []ReviewRow
	for _, kind := range tiers {
		tier := Tier{Kind: kind}
		for _, p := range piles[kind] {
			m, err := b.merchant(kind, p)
			if err != nil {
				return Review{}, err
			}
			tier.Count += len(p.hits)
			tier.Merchants = append(tier.Merchants, m)
			if kind == TierSure && m.Suggested != nil {
				out.Sure = append(out.Sure, Categorized{Transactions: m.Transactions, CategoryID: m.Suggested.CategoryID})
				out.SureCount += len(m.Transactions)
			}
			flat = append(flat, ReviewRow{Merchant: m, Tier: kind})
			out.SeveralPayments = out.SeveralPayments || len(m.Transactions) > 1
			out.Members = out.Members || m.ForOthers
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
	sortReviewRows(flat, view.Sort, view.Down)
	out.ShopCount = len(flat)
	if view.Limit > 0 {
		out.Skipped = skipped(view.Skip, view.Limit, len(flat))
		flat = flat[out.Skipped:min(out.Skipped+view.Limit, len(flat))]
	}
	if order := b.placeOrder(piles); len(order) > 0 {
		out.FirstID = order[0]
	}
	out.Rows = flat
	return out, nil
}

// sortReviewRows puts waiting shops in the order of the table. SortUsual keeps the tier order.
// Empty values and totals with a missing exchange rate stay last either way.
func sortReviewRows(rows []ReviewRow, by Sort, down bool) {
	if by == SortUsual || len(rows) < 2 {
		return
	}
	type placed struct {
		row   ReviewRow
		text  string
		value int64
		known bool
	}
	all := make([]placed, len(rows))
	for i, r := range rows {
		p := placed{row: r}
		switch by {
		case SortDay:
			p.value, p.known = r.To.Unix(), !r.To.IsZero()
		case SortAmount:
			p.value, p.known = r.Total.Amount.Amount, len(r.Total.Missing) == 0
		default:
			p.text = strings.ToLower(reviewSortText(r, by))
			p.known = p.text != ""
		}
		all[i] = p
	}
	slices.SortStableFunc(all, func(x, y placed) int {
		if x.known != y.known {
			if x.known {
				return -1
			}
			return 1
		}
		order := cmp.Or(cmp.Compare(x.value, y.value), strings.Compare(x.text, y.text))
		if down {
			order = -order
		}
		return cmp.Or(order, compareReviewTie(x.row, y.row, by))
	})
	for i, p := range all {
		rows[i] = p.row
	}
}

func reviewSortText(r ReviewRow, by Sort) string {
	switch by {
	case SortPayee:
		if r.Unpaired && r.Payee == "" {
			return r.Account
		}
		return r.Payee
	case SortCategory:
		if r.Suggested != nil {
			return r.Suggested.Category
		}
		return r.Category
	case SortAccount:
		return strings.Join(r.Accounts, ", ")
	case SortMember:
		if r.ForOthers {
			return memberSortKey(r.Members, r.ForHousehold)
		}
	}
	return ""
}

func compareReviewTie(x, y ReviewRow, by Sort) int {
	if by == SortDay {
		return cmp.Or(x.From.Compare(y.From), strings.Compare(strings.ToLower(x.Payee), strings.ToLower(y.Payee)), strings.Compare(x.ID, y.ID))
	}
	return cmp.Or(y.To.Compare(x.To), strings.Compare(strings.ToLower(x.Payee), strings.ToLower(y.Payee)), strings.Compare(x.ID, y.ID))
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
	if err != nil {
		return Merchant{}, err
	}
	var category string
	var byItself bool
	var times int
	if kind == TierCheck && !rows[0].HasSplits() && !rows[0].IsTransfer() {
		if catID := b.categoryInUse(rows[0].CategoryID); catID != "" {
			category = b.category[catID].Name
			byItself = slices.ContainsFunc(rows, b.byItself)
			if times, err = b.times(rows[0]); err != nil {
				return Merchant{}, err
			}
		}
	}
	canAccept := kind == TierTransfer || (kind == TierCheck && !slices.ContainsFunc(rows, b.lacksCategory))
	accounts, members, forOthers, forHousehold := b.merchantPeople(rows)
	return Merchant{
		ID: p.id, Payee: p.payee, Transactions: refs, Suggested: p.suggested, Account: p.account, Total: total,
		Category: category, ByItself: byItself, Times: times, CanAccept: canAccept,
		From: dateutil.CalendarDayUTC(rows[len(rows)-1].Date), To: dateutil.CalendarDayUTC(rows[0].Date),
		Unpaired: kind == TierBroken && rows[0].IsTransfer(), Unbalanced: kind == TierBroken && rows[0].HasSplits() && !rows[0].SplitsReconcile(),
		Unfiled: kind == TierBroken && rows[0].HasSplits() && b.lacksCategory(rows[0]),
		Loose:   loose, Excess: excess, Accounts: accounts, Members: members, ForOthers: forOthers, ForHousehold: forHousehold,
	}, nil
}

// merchantPeople returns the sorted unique account names and member names for a shop's waiting rows.
func (b *books) merchantPeople(rows []domain.Transaction) (accounts, members []string, forOthers, forHousehold bool) {
	seenAcct, seenMember := map[string]bool{}, map[string]bool{}
	for _, t := range rows {
		if name := b.account[t.AccountID].Name; name != "" && !seenAcct[name] {
			seenAcct[name] = true
			accounts = append(accounts, name)
		}
		if b.forOthers(t) {
			forOthers = true
			if slices.Contains(t.Owners(), domain.GroupOwnerID) {
				forHousehold = true
			}
			for _, name := range b.namesOf(t.Owners()) {
				if name != "" && !seenMember[name] {
					seenMember[name] = true
					members = append(members, name)
				}
			}
		}
	}
	byName := func(a, b string) int {
		return cmp.Or(strings.Compare(strings.ToLower(a), strings.ToLower(b)), strings.Compare(a, b))
	}
	slices.SortFunc(accounts, byName)
	slices.SortFunc(members, byName)
	return accounts, members, forOthers, forHousehold
}

// booked adds up amounts as they were booked, whatever they count as.
func (b *books) booked(rows []domain.Transaction) (kernel.Total, error) {
	sum := b.summer()
	for _, t := range rows {
		if err := sum.add(t.Amount); err != nil {
			return kernel.Total{}, err
		}
	}
	return sum.total(), nil
}
