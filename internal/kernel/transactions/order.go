// SPDX-License-Identifier: MIT

package transactions

import (
	"cmp"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// sorted puts hits, which come newest first, in the order of a table. What has nothing to sort by, such
// as an amount without an exchange rate, comes last whichever way the rest goes. Hits that are the same
// stay newest first.
func (f *filter) sorted(hits []hit) ([]hit, error) {
	type placed struct {
		hit   *hit // a hit is about a kilobyte, so it is not what the sort moves around
		text  string
		value int64
		known bool
	}
	all := make([]placed, len(hits))
	for i, h := range hits {
		p := placed{hit: &hits[i]}
		switch f.view.Sort {
		case SortUsual:
			// Those without a category first.
			p.known = true
			if !f.b.lacksCategory(h.Transaction) {
				p.value = 1
			}
		case SortDay:
			p.value, p.known = h.Date.Unix(), !h.Date.IsZero()
		case SortAmount:
			var err error
			if p.value, p.known, err = f.b.shownValue(h, f); err != nil {
				return nil, err
			}
		default:
			p.text = strings.ToLower(f.b.sortText(h, f.view.Sort))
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
		by := cmp.Or(cmp.Compare(x.value, y.value), strings.Compare(x.text, y.text))
		if f.view.Down && f.view.Sort != SortUsual {
			return -by
		}
		return by
	})
	out := make([]hit, len(all))
	for i, p := range all {
		out[i] = *p.hit
	}
	return out, nil
}

// sortText is what a column of names says about a hit, or nothing.
func (b *books) sortText(h hit, by Sort) string {
	switch by {
	case SortPayee:
		if other := b.account[h.TransferAccountID].Name; h.IsTransfer() && other != "" {
			return other
		}
		return b.payee(h.Transaction)
	case SortCategory:
		if h.IsTransfer() || h.HasSplits() {
			return ""
		}
		return b.category[h.CategoryID].Name
	case SortAccount:
		return b.account[h.AccountID].Name
	case SortMember:
		if !b.forOthers(h.Transaction) {
			return ""
		}
		return memberSortKey(b.namesOf(h.Owners()), slices.Contains(h.Owners(), domain.GroupOwnerID))
	}
	return ""
}

// memberSortKey returns the sort key for the For column. Household-only entries always come first
// (and last when descending), regardless of any member's name, without depending on the word
// "group" falling between letters. People follow in name order, and a member combined with the
// household comes right after that member alone.
func memberSortKey(members []string, household bool) string {
	if len(members) == 0 {
		if household {
			return "\x00"
		}
		return ""
	}
	key := "\x01" + strings.Join(members, " ")
	if household {
		key += " \x00"
	}
	return key
}

// shownValue is the amount that a row shows, in the household's currency and with the sign it has there.
func (b *books) shownValue(h hit, f *filter) (int64, bool, error) {
	shown, err := listed(h)
	if err != nil {
		return 0, false, err
	}
	if h.IsTransfer() && len(f.view.AccountIDs) != 1 {
		if shown, err = shown.AbsChecked(); err != nil {
			return 0, false, err
		}
	}
	converted, err := b.rates.Convert(shown, b.rates.Base)
	if currency.NoRate(err) {
		return 0, false, nil
	}
	return converted.Amount, err == nil, err
}

// lacksCategory reports that a payment, or a part of a split one, is in no category or in one that is
// gone. Transfers and corrections are not asked for one.
func (b *books) lacksCategory(t domain.Transaction) bool {
	return t.NeedsCategory(func(id string) bool { return b.categoryInUse(id) != "" })
}
