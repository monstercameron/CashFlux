// SPDX-License-Identifier: MIT

package transactions

import (
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/dedupe"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/caticon"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payeealias"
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
	out := Row{Ref: ref, Day: h.Date, Amount: amount, Flow: flowOf(h.Transaction), Parts: len(h.Splits),
		AccountID: h.AccountID, Account: b.account[h.AccountID].Name, Members: b.namesOf(h.Owners()), ForOthers: b.forOthers(h.Transaction),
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
	out.CanMakeTemplate = out.CanCategorize
	out.CanAccept = out.ByItself || out.Waiting && (!b.lacksCategory(h.Transaction) || tier == TierTransfer)
	if out.Waiting {
		if tier == TierSure || tier == TierUnsure || tier == TierOpen {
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
		switch {
		case len(account.OwnershipShares) > 0:
			if account.OwnershipShares[id] > 0 {
				owns[id] = true
			}
		case account.IsShared():
			owns[id] = true
		default:
			if id == account.OwnerID {
				owns[id] = true
			}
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
		if _, ok := b.member[id]; !ok {
			return false
		}
		return len(owns) != 1 || !owns[id]
	}
	named := make(map[string]bool, len(owners))
	for _, id := range owners {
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
	times, err := b.times(h.Transaction)
	if err != nil {
		return err
	}
	if _, err := b.twice(); err != nil {
		return err
	}
	switch {
	case b.later(h.Transaction):
		out.Mark = MarkLater
	case h.part:
		out.Mark = MarkPart
	case uneven(h.Transaction):
		out.Mark = MarkUneven
	case out.Back != nil:
		out.Mark = MarkBack
	case b.double[h.ID]:
		out.Mark = MarkTwice
	case b.unpaired(h.Transaction):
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
			all, err := kernel.List(b.r, kernel.Transactions)
			if err != nil {
				return twiceCached{}, err
			}
			accounts, err := kernel.List(b.r, kernel.Accounts)
			if err != nil {
				return twiceCached{}, err
			}
			links, err := kernel.List(b.r, kernel.TxnLinks)
			if err != nil {
				return twiceCached{}, err
			}
			aliases, err := kernel.List(b.r, kernel.PayeeAliases)
			if err != nil {
				return twiceCached{}, err
			}
			settings, err := kernel.Settings(b.r)
			if err != nil {
				return twiceCached{}, err
			}
			copies, err := kernelread.CopiesWith(b.r, dedupe.Books{
				Transactions: all, Accounts: accounts, Links: links,
				Rates: kernelread.Rates(settings), Name: payeealias.NewResolver(aliases).Resolve,
			})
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

type paidLookup func(shop, currency, except string) []int64

// enoughPayments is how many payments it takes to say what is usual.
const enoughPayments = 3

// spentAt returns what was paid at a payee in the twelve months up to today, the smallest first. One
// payment can be left out, so that it is not compared with itself.
func (b *books) spentAt(shop, currency, except string) []int64 {
	if b.paid == nil {
		paid, err := kernel.Cached(b.r, "transactions.paid", b.today.Format(time.DateOnly), paidDeps, nil, func() (paidLookup, error) {
			aliases, err := kernel.List(b.r, kernel.PayeeAliases)
			if err != nil {
				return nil, err
			}
			own := &books{r: b.r, now: b.now, today: b.today, names: payeealias.NewResolver(aliases)}
			byHabit := make(map[habit][]paidItem)
			since := own.today.AddDate(-1, 0, 0)
			if err := kernel.Each(b.r, kernel.Transactions, func(t domain.Transaction) error {
				if flowOf(t) == Out && t.Date.After(since) && !own.later(t) {
					key := habit{own.shop(t), t.Amount.Currency}
					byHabit[key] = append(byHabit[key], paidItem{id: t.ID, abs: t.Amount.Abs().Amount})
				}
				return nil
			}); err != nil {
				return nil, err
			}
			var mu sync.Mutex
			sorted := make(map[habit]bool)
			return func(shop, currency, except string) []int64 {
				key := habit{shop, currency}
				items := byHabit[key]
				if len(items) == 0 {
					return nil
				}
				mu.Lock()
				if !sorted[key] {
					slices.SortStableFunc(items, func(x, y paidItem) int {
						switch {
						case x.abs < y.abs:
							return -1
						case x.abs > y.abs:
							return 1
						}
						return 0
					})
					sorted[key] = true
				}
				mu.Unlock()
				out := make([]int64, 0, len(items))
				for _, it := range items {
					if it.id != except {
						out = append(out, it.abs)
					}
				}
				return out
			}, nil
		})
		if err == nil {
			b.paid = paid
		}
	}
	if b.paid == nil {
		return nil
	}
	return b.paid(shop, currency, except)
}

// times returns how many times the usual amount a payment is, rounded down. It is 0 when nothing is
// known to be usual.
func (b *books) times(t domain.Transaction) (int, error) {
	if flowOf(t) != Out || t.Date.Before(b.today.AddDate(-1, 0, 0)) || b.shop(t) == "" {
		return 0, nil
	}
	others := b.spentAt(b.shop(t), t.Amount.Currency, t.ID)
	if len(others) < enoughPayments {
		return 0, nil
	}
	usual := others[len(others)/2]
	size, err := t.Amount.AbsChecked()
	if err != nil || usual == 0 {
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
	paid := b.spentAt(b.shop(t), code, "")
	if len(paid) < enoughPayments {
		return nil, nil
	}
	total, err := money.SumMinor(paid...)
	if err != nil {
		return nil, err
	}
	quarter := len(paid) / 4
	return &Usual{Low: money.New(paid[quarter], code), High: money.New(paid[len(paid)-1-quarter], code),
		Count: len(paid), Total: money.New(total, code)}, nil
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
