// SPDX-License-Identifier: MIT

package transactions

import (
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/dedupe"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/caticon"
	"github.com/monstercameron/CashFlux/internal/money"
)

// row describes a hit in a list. In the list of one account a transfer has a sign, because there it
// matters which way the money went.
func (b *books) row(h hit, f *filter) (Row, error) {
	ref, err := b.ref(h.ID)
	if err != nil {
		return Row{}, err
	}
	amount, err := listed(h)
	if err != nil {
		return Row{}, err
	}
	out := Row{Ref: ref, Day: h.Date, Amount: amount, MoneyBack: h.IsMoneyBack(), Flow: flowOf(h.Transaction), Parts: len(h.Splits),
		AccountID: h.AccountID, Account: b.account[h.AccountID].Name, Members: b.namesOf(h.Owners()),
		ForOthers: b.forOthers(h.Transaction), ForHousehold: slices.Contains(h.Owners(), domain.GroupOwnerID),
		NoCategory: b.lacksCategory(h.Transaction), ByItself: b.byItself(h.Transaction), Cleared: h.Cleared, LeftOut: h.ExcludeFromReports && !h.IsBalanceCheckpoint()}
	if h.part {
		whole := h.Amount
		out.Of = &whole
	}
	if h.IsTransfer() {
		out.Other = b.account[h.TransferAccountID].Name
		out.Arrives = b.arrives(h.Transaction)
		if f == nil || len(f.view.AccountIDs) != 1 {
			if out.Amount, err = amount.AbsChecked(); err != nil {
				return Row{}, err
			}
		}
	} else {
		out.Payee = b.payee(h.Transaction)
	}
	if category, ok := b.category[h.CategoryID]; ok && !h.HasSplits() {
		out.CategoryID, out.Category, out.CategoryIcon = category.ID, category.Name, b.iconOf(category)
	}
	if out.Loose, out.Excess, err = unevenBy(h.Transaction); err != nil {
		return Row{}, err
	}
	counter, err := b.counterOf()
	if err != nil {
		return Row{}, err
	}
	if back, ok := counter.Back(h.ID); ok {
		out.Back = &back
	}
	tier, suggested, err := b.tierWithSuggestion(h.Transaction)
	if err != nil {
		return Row{}, err
	}
	out.Waiting = tier != ""
	out.CanCategorize = !h.IsTransfer() && !h.IsBalanceCheckpoint()
	out.CanUnfile = out.ByItself
	out.CanEndTransfer = h.IsTransfer()
	canPair, err := b.canPair(h.Transaction)
	if err != nil {
		return Row{}, err
	}
	out.CanTransfer = canPair && b.hasOtherTransferAccount(h.Transaction)
	out.CanMakeTemplate = out.CanCategorize
	out.CanAccept = out.ByItself || out.Waiting && (!b.lacksCategory(h.Transaction) || tier == TierTransfer)
	if out.Waiting {
		if tier == TierSure || tier == TierUnsure || tier == TierCheck || tier == TierOpen {
			out.Suggested = suggested
		} else if out.Suggested, err = b.suggest(h.Transaction); err != nil {
			return Row{}, err
		}
	}
	return out, b.mark(&out, h, f)
}

func (b *books) ownersOf(accountID string) map[string]bool {
	if b.owners != nil {
		if owns, ok := b.owners[accountID]; ok {
			return owns
		}
	} else {
		b.owners = make(map[string]map[string]bool, len(b.accounts))
	}
	account := b.account[accountID]
	owns := make(map[string]bool, len(b.member))
	for id := range b.member {
		if account.OwnedBy(id) || len(account.OwnershipShares) == 0 && account.InViewOf(id) {
			owns[id] = true
		}
	}
	b.owners[accountID] = owns
	return owns
}

// forOthers reports whether a transaction names people who are not simply those its account belongs to.
func (b *books) forOthers(t domain.Transaction) bool {
	if t.IsTransfer() {
		return false
	}
	owners := t.Owners()
	if len(owners) == 0 {
		return false
	}
	owns := b.ownersOf(t.AccountID)
	if len(owners) == 1 {
		id := owners[0]
		if id == domain.GroupOwnerID {
			return len(owns) == 1
		}
		if _, ok := b.member[id]; !ok {
			return false
		}
		return len(owns) != 1 || !owns[id]
	}
	named := make(map[string]bool, len(owners))
	for _, id := range owners {
		if id == domain.GroupOwnerID {
			return true
		}
		if _, ok := b.member[id]; ok {
			named[id] = true
		}
	}
	return len(named) > 0 && !maps.Equal(named, owns)
}

func (b *books) namesOf(memberIDs []string) []string {
	var out []string
	for _, id := range memberIDs {
		if m, ok := b.member[id]; ok {
			out = append(out, m.Name)
		}
	}
	return out
}

// mark says the one thing about a row that is most worth knowing.
func (b *books) mark(out *Row, h hit, f *filter) error {
	if b.paid == nil {
		if err := kernel.Turn(b.r); err != nil {
			return err
		}
	}
	times, err := b.times(h.Transaction)
	if err != nil {
		return err
	}
	if b.double == nil {
		if err := kernel.Turn(b.r); err != nil {
			return err
		}
	}
	if _, err := b.twice(); err != nil {
		return err
	}
	unpaired, err := b.unpaired(h.Transaction)
	if err != nil {
		return err
	}
	switch {
	case b.later(h.Transaction):
		out.Mark = MarkLater
	case h.part:
		out.Mark = MarkPart
	case uneven(h.Transaction):
		out.Mark = MarkUneven
	case out.Back != nil || out.MoneyBack:
		out.Mark = MarkBack
	case b.double[h.ID]:
		out.Mark = MarkTwice
	case unpaired:
		out.Mark = MarkUnpaired
	case times >= 2:
		out.Mark, out.Times = MarkHigh, times
	case out.LeftOut:
		out.Mark = MarkLeftOut
	case f != nil && f.text != "" && !f.says(h.Transaction):
		out.Mark, out.Matched = MarkFound, h.Note
	}
	return nil
}

// twice returns the number of groups that are probably one payment, as every page counts them.
// What somebody kept as separate is not among them.
func (b *books) twice() (int, error) {
	if b.double == nil {
		got, err := kernel.Cached(b.r, "transactions.twice", "", twiceDeps, cloneTwice, func() (twiceCached, error) {
			copies, err := kernelread.KeptCopies(b.r)
			if err != nil {
				return twiceCached{}, err
			}
			open := slices.DeleteFunc(kernelread.Open(copies), func(c dedupe.Copies) bool { return !c.Likely })
			double := make(map[string]bool)
			for _, group := range open {
				for _, entry := range group.Entries {
					for _, t := range entry.Rows() {
						double[t.ID] = true
					}
				}
			}
			return twiceCached{count: len(open), double: double}, nil
		})
		if err != nil {
			return 0, err
		}
		b.twiceCount, b.double = got.count, got.double
	}
	return b.twiceCount, nil
}

// habit is a payee in one currency.
type habit struct{ shop, currency string }

type paidItem struct {
	id  string
	abs int64
}

type paidSpan struct {
	start  int
	end    int
	sorted bool
}

type paidBook struct {
	mu    sync.Mutex
	flat  []paidItem
	spans []paidSpan
	index map[habit]int
	full  *paidBook // the same payments before anything came back
}

func (p *paidBook) slice(shop, currency string) []paidItem {
	idx, ok := p.index[habit{shop, currency}]
	if !ok {
		return nil
	}
	p.mu.Lock()
	s := &p.spans[idx]
	items := p.flat[s.start:s.end]
	if !s.sorted {
		slices.SortStableFunc(items, func(x, y paidItem) int {
			switch {
			case x.abs < y.abs:
				return -1
			case x.abs > y.abs:
				return 1
			}
			return 0
		})
		s.sorted = true
	}
	p.mu.Unlock()
	return items
}

func (p *paidBook) median(shop, currency, except string) (int64, bool) {
	idx, ok := p.index[habit{shop, currency}]
	if !ok {
		return 0, false
	}
	if s := &p.spans[idx]; s.end-s.start < enoughPayments { // not a copy: slice can be setting sorted
		return 0, false
	}
	items := p.slice(shop, currency)
	count := 0
	for _, it := range items {
		if it.id != except {
			count++
		}
	}
	if count < enoughPayments {
		return 0, false
	}
	target := count / 2
	seen := 0
	for _, it := range items {
		if it.id == except {
			continue
		}
		if seen == target {
			return it.abs, true
		}
		seen++
	}
	return 0, false
}

// enoughPayments is how many payments it takes to say what is usual.
const enoughPayments = 3

// shopYearMonths is the calendar-month window shared by Usual and the shop "Show all" link.
const shopYearMonths = 12

func shopYear(today time.Time) days {
	return daysOf(Time{Kind: Months, Months: shopYearMonths}, today)
}

func shopYearView(shop string) View {
	return View{Shop: shop, Time: Time{Kind: Months, Months: shopYearMonths}}
}

// paidBook returns what was paid at each payee in the last twelve calendar months up to today,
// leaving out entries excluded from reports and netting linked refunds.
func (b *books) paidBook() (*paidBook, error) {
	if b.paid == nil {
		paid, err := kernel.Cached(b.r, "transactions.paid", b.today.Format(time.DateOnly), paidDeps, nil, func() (*paidBook, error) {
			if err := b.touchPayeeAliases(); err != nil {
				return nil, err
			}
			counter, err := kernelread.ReadCounter(b.r, b.today)
			if err != nil {
				return nil, err
			}
			head := make(map[habit]int, 128)
			var items []paidItem
			var full []int64 // of each item, before anything came back
			var next []int
			since := shopYear(b.today).from
			if err := kernel.EachRef(b.r, kernel.Transactions, func(t *domain.Transaction) error {
				if dateutil.CalendarDayUTC(t.Date).Before(since) || flowOf(*t) != Out || b.later(*t) || !t.CountsInReports() {
					return nil
				}
				entry, err := counter.Count(*t)
				if err != nil {
					return err
				}
				if !entry.IsPayment() {
					return nil
				}
				size, err := t.Amount.AbsChecked()
				if err != nil {
					return err
				}
				full = append(full, size.Amount)
				key := habit{b.shopOf(t), t.Amount.Currency}
				pos := len(items)
				items = append(items, paidItem{id: t.ID, abs: entry.Own.Abs().Amount})
				next = append(next, head[key])
				head[key] = pos + 1
				return nil
			}); err != nil {
				return nil, err
			}
			flat := make([]paidItem, 0, len(items))
			fullFlat := make([]paidItem, 0, len(items))
			spans := make([]paidSpan, 0, len(head))
			index := make(map[habit]int, len(head))
			for key, h := range head {
				start := len(flat)
				for p := h; p != 0; p = next[p-1] {
					flat = append(flat, items[p-1])
					fullFlat = append(fullFlat, paidItem{id: items[p-1].id, abs: full[p-1]})
				}
				index[key] = len(spans)
				spans = append(spans, paidSpan{start: start, end: len(flat)})
			}
			return &paidBook{flat: flat, spans: spans, index: index,
				full: &paidBook{flat: fullFlat, spans: slices.Clone(spans), index: index}}, nil
		})
		if err != nil {
			return nil, err
		}
		b.paid = paid
	}
	return b.paid, nil
}

// spentAt returns what was paid at a payee in the twelve months up to today, the smallest first. One
// payment can be left out, so that it is not compared with itself.
func (b *books) spentAt(shop, currency, except string) ([]int64, error) {
	pb, err := b.paidBook()
	if err != nil {
		return nil, err
	}
	items := pb.slice(shop, currency)
	if len(items) == 0 {
		return nil, nil
	}
	out := make([]int64, 0, len(items))
	for _, it := range items {
		if it.id != except {
			out = append(out, it.abs)
		}
	}
	return out, nil
}

// times returns how many times the usual amount a payment is, rounded down. It is 0 when nothing is
// known to be usual.
func (b *books) times(t domain.Transaction) (int, error) {
	if flowOf(t) != Out || !shopYear(b.today).has(t.Date) || b.shop(t) == "" {
		return 0, nil
	}
	pb, err := b.paidBook()
	if err != nil {
		return 0, err
	}
	usual, ok := pb.full.median(b.shop(t), t.Amount.Currency, t.ID)
	if !ok || usual == 0 {
		return 0, nil
	}
	size, err := t.Amount.AbsChecked()
	if err != nil {
		return 0, err
	}
	return int(size.Amount / usual), nil
}

// usual returns what a payee costs, or nil when there are too few payments to tell.
func (b *books) usual(t domain.Transaction) (*Usual, error) {
	if t.IsTransfer() || b.shop(t) == "" {
		return nil, nil
	}
	code := t.Amount.Currency
	paid, err := b.spentAt(b.shop(t), code, "")
	if err != nil {
		return nil, err
	}
	if len(paid) < enoughPayments {
		return nil, nil
	}
	total, err := money.SumMinor(paid...)
	if err != nil {
		return nil, err
	}
	quarter := len(paid) / 4
	listed, err := b.shopYearListed(b.payee(t), code)
	if err != nil {
		return nil, err
	}
	return &Usual{Low: money.New(paid[quarter], code), High: money.New(paid[len(paid)-1-quarter], code),
		Count: len(paid), Total: money.New(total, code), Listed: listed}, nil
}

// shopYearListed counts what opening shopYearView(shop) shows, or returns 0 when more than one
// currency appears so the button does not show a misleading number.
func (b *books) shopYearListed(shop, code string) (int, error) {
	f, err := b.filterOf(shopYearView(shop))
	if err != nil {
		return 0, err
	}
	hits, err := f.find(f.days.has)
	if err != nil {
		return 0, err
	}
	for _, h := range hits {
		if h.Amount.Currency != code {
			return 0, nil
		}
	}
	return len(hits), nil
}

// refs returns the ids with the stamps of what was read.
func (b *books) refs(rows []domain.Transaction) ([]Ref, error) {
	out := make([]Ref, 0, len(rows))
	for _, t := range rows {
		ref, err := b.ref(t.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, ref)
	}
	return out, nil
}

// summed adds up what hits count for: money that came in, less what was spent.
func (b *books) summed(hits []hit) (kernel.Total, error) {
	sum := b.summer()
	for _, h := range hits {
		if err := b.addCounted(sum, h); err != nil {
			return kernel.Total{}, err
		}
	}
	return sum.total(), nil
}

// iconOf names the glyph of a category: its own, or the one of a category above it.
func (b *books) iconOf(category domain.Category) string {
	if b.icons != nil {
		if icon, ok := b.icons[category.ID]; ok {
			return icon
		}
	} else {
		b.icons = make(map[string]string, len(b.categories))
	}
	var above []domain.Category
	for at := category; at.ParentID != "" && len(above) < len(b.category); {
		parent, ok := b.category[at.ParentID]
		if !ok {
			break
		}
		above, at = append(above, parent), parent
	}
	icon := caticon.ForChain(category, above)
	b.icons[category.ID] = icon
	return icon
}
