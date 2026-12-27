// SPDX-License-Identifier: MIT

package loans

import (
	"maps"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/debtsign"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
)

// What the household is told about the part of a payment that does not lower a loan. The arguments are
// the name of the loan and the amount.
const (
	NoticeInterest = "loans.notice.interest"
	NoticeIncluded = "loans.notice.included"
)

// share is a part of a loan payment that does not lower the debt. It is booked on the loan next to
// the payment, once a month.
type share struct {
	repay.Part
	desc, notice string
}

var (
	interestShare = share{Part: repay.InterestPart, desc: "Interest, estimated", notice: NoticeInterest}
	includedShare = share{Part: repay.IncludedPart, desc: "Taxes and insurance, estimated", notice: NoticeIncluded}
)

// book is one loan while a command changes its payments or terms.
type book struct{ *repay.Book }

// bookShares keeps the interest, and what else a payment contains, next to the payments of loans
// (#561). Payments that were saved before this was so are left alone. The rules are those of
// repay.Book.Follow, which previews of a payment go by as well.
func bookShares(tx *kernel.Tx) error {
	deltas, err := kernel.Deltas(tx, kernel.Transactions)
	if err != nil {
		return err
	}
	acctDeltas, err := kernel.Deltas(tx, kernel.Accounts)
	if err != nil {
		return err
	}
	touched := map[string][]repay.Change{}
	for _, d := range deltas {
		ids := map[string]bool{}
		for _, row := range []*domain.Transaction{d.Before, d.After} {
			if row != nil && !ids[row.AccountID] {
				ids[row.AccountID] = true
				touched[row.AccountID] = append(touched[row.AccountID], repay.Change{Before: d.Before, After: d.After})
			}
		}
	}
	scopes := map[string]repay.Scope{}
	for _, d := range acctDeltas {
		if d.After != nil && d.After.IsInstallment() {
			if all, from, ok := repay.TermsScope(d.Before, *d.After); ok {
				scopes[d.After.ID] = repay.Scope{All: all, From: from}
				if _, seen := touched[d.After.ID]; !seen {
					touched[d.After.ID] = nil
				}
			}
		}
	}
	if len(touched) == 0 {
		return nil
	}
	for _, id := range slices.Sorted(maps.Keys(touched)) {
		account, found, err := kernel.Get(tx, kernel.Accounts, id)
		if err != nil {
			return err
		}
		if !found || !account.IsInstallment() {
			continue
		}
		all, err := kernel.List(tx, kernel.Transactions)
		if err != nil {
			return err
		}
		b := book{repay.NewBook(account, all, tx.Now())}
		if err := b.update(tx, touched[id], scopes[id]); err != nil {
			return err
		}
	}
	return nil
}

// update brings included shares and interest up to date for one loan. Included shares run first so
// interest sees updated escrow entries in earlier months; notices still report interest before escrow.
func (b book) update(tx *kernel.Tx, changes []repay.Change, scope repay.Scope) error {
	includedTotal, err := b.follow(tx, includedShare, changes, scope)
	if err != nil {
		return err
	}
	interestTotal, err := b.follow(tx, interestShare, changes, scope)
	if err != nil {
		return err
	}
	if interestTotal > 0 {
		tx.Notify(interestShare.notice, b.Account.Name, money.New(interestTotal, b.Account.Currency))
	}
	if includedTotal > 0 {
		tx.Notify(includedShare.notice, b.Account.Name, money.New(includedTotal, b.Account.Currency))
	}
	return nil
}

// follow brings one part of the payments up to date with the changes of a command and returns the
// total newly booked amount for notices.
func (b book) follow(tx *kernel.Tx, s share, changes []repay.Change, scope repay.Scope) (int64, error) {
	done, err := b.Follow(s.Part, changes, scope)
	if err != nil {
		return 0, err
	}
	return b.write(tx, s, done)
}

// write saves what the book did to its entries, and returns the total that was newly booked.
func (b book) write(tx *kernel.Tx, s share, done []repay.Booked) (int64, error) {
	total := int64(0)
	for _, d := range done {
		switch {
		case d.After == nil:
			if _, err := kernel.Delete(tx, kernel.Transactions, d.Before.ID); err != nil {
				return 0, err
			}
		case d.Before != nil:
			if err := kernel.Put(tx, kernel.Transactions, b.keep(debtsign.Mark(*d.After, d.Before, b.Account))); err != nil {
				return 0, err
			}
		default:
			entry := *d.After
			entry.Desc, entry.MemberIDs = s.desc, slices.Clone(d.Payment.MemberIDs)
			if !entry.HasSplits() {
				entry.CategoryID = b.category(s)
			}
			if err := kernel.Create(tx, kernel.Transactions, b.keep(debtsign.Mark(entry, nil, b.Account))); err != nil {
				return 0, err
			}
			var err error
			if total, err = money.Add(total, -b.Stated(entry)); err != nil {
				return 0, err
			}
		}
	}
	return total, nil
}

// keep puts an entry as it is saved in the place of the one the book has, and returns it.
func (b book) keep(entry domain.Transaction) domain.Transaction {
	if i := b.Find(entry.ID); i >= 0 {
		b.Rows[i] = entry
	}
	return entry
}

// category is the one the household gave the latest of these entries that has one. An entry that was turned
// into money coming in says nothing about what is charged.
func (b book) category(s share) string {
	latest := domain.Transaction{}
	for _, row := range b.Rows {
		if strings.HasPrefix(row.ID, s.Prefix) && row.CategoryID != "" && b.Stated(row) < 0 && !row.Date.Before(latest.Date) {
			latest = row
		}
	}
	return latest.CategoryID
}
