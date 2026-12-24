// SPDX-License-Identifier: MIT

package loans

import (
	"maps"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/dateutil"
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
	prefix, desc, notice string
	// of works the part out for a payment, or returns zero when there is none.
	of func(b book, payment domain.Transaction) (int64, error)
}

var shares = []share{
	{prefix: repay.InterestPrefix, desc: "Interest, estimated", notice: NoticeInterest, of: func(b book, payment domain.Transaction) (int64, error) {
		return b.Interest(payment)
	}},
	{prefix: repay.IncludedPrefix, desc: "Taxes and insurance, estimated", notice: NoticeIncluded, of: func(b book, payment domain.Transaction) (int64, error) {
		return b.Included(payment), nil
	}},
}

// book is one loan while a command changes its payments.
type book struct{ *repay.Book }

// bookShares keeps the interest, and what else a payment contains, next to the payments of loans
// (#561). A payment that is new gets them, one that moves to another month takes them along, and with
// the last payment of a month they go. Payments that were saved before this was so are left alone. The
// rules are modeled in formal/loans/LoanInterest.tla.
func bookShares(tx *kernel.Tx) error {
	deltas, err := kernel.Deltas(tx, kernel.Transactions)
	if err != nil {
		return err
	}
	touched := map[string][]kernel.Delta[domain.Transaction]{}
	for _, d := range deltas {
		ids := map[string]bool{}
		for _, row := range []*domain.Transaction{d.Before, d.After} {
			if row != nil && !ids[row.AccountID] {
				ids[row.AccountID] = true
				touched[row.AccountID] = append(touched[row.AccountID], d)
			}
		}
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
		for _, s := range shares {
			if err := b.follow(tx, s, touched[id]); err != nil {
				return err
			}
		}
	}
	return nil
}

// follow brings one part of the payments up to date with the changes of a command.
func (b book) follow(tx *kernel.Tx, s share, deltas []kernel.Delta[domain.Transaction]) error {
	var fresh []domain.Transaction // payments that need their part booked
	left := map[string]bool{}      // months whose entry may have to go
	for _, d := range deltas {
		before, after := b.IsPayment(d.Before), b.IsPayment(d.After)
		moved := before && after && repay.MonthOf(d.Before.Date) != repay.MonthOf(d.After.Date)
		switch {
		case after && (d.Before == nil || d.Before.AccountID != b.Account.ID):
			fresh = append(fresh, *d.After)
		case moved && b.Find(repay.ShareID(s.prefix, b.Account.ID, d.Before.Date)) >= 0:
			fresh = append(fresh, *d.After)
		}
		if before && (!after || moved) {
			left[repay.MonthOf(d.Before.Date)] = true
		}
		if d.After != nil && b.IsCharge(*d.After) {
			left[repay.MonthOf(d.After.Date)] = true
		}
	}
	for _, at := range slices.Sorted(maps.Keys(left)) {
		if err := b.release(tx, s, at); err != nil {
			return err
		}
	}
	slices.SortFunc(fresh, func(x, y domain.Transaction) int {
		if c := x.Date.Compare(y.Date); c != 0 {
			return c
		}
		return strings.Compare(x.ID, y.ID)
	})
	total := int64(0)
	for i, payment := range fresh {
		if i > 0 && repay.MonthOf(fresh[i-1].Date) == repay.MonthOf(payment.Date) {
			continue
		}
		amount, err := b.add(tx, s, payment, fresh)
		if err != nil {
			return err
		}
		if total, err = money.Add(total, amount); err != nil {
			return err
		}
	}
	if total > 0 {
		tx.Notify(s.notice, b.Account.Name, money.New(total, b.Account.Currency))
	}
	return nil
}

// release takes back the entry of a month in which nothing is paid any more, or for which the
// lender's own charge is on record. One that was matched with a statement or turned into a transfer stays.
func (b book) release(tx *kernel.Tx, s share, at string) error {
	i := b.Find(s.prefix + b.Account.ID + "-" + at)
	if i < 0 || b.Rows[i].Cleared || b.Rows[i].IsTransfer() {
		return nil
	}
	entry := b.Rows[i]
	pays := slices.ContainsFunc(b.Rows, func(row domain.Transaction) bool { return repay.MonthOf(row.Date) == at && b.IsPayment(&row) })
	if pays && !b.Charged(entry.Date, b.Stated(entry)) {
		return nil
	}
	b.Rows = slices.Delete(b.Rows, i, i+1)
	_, err := kernel.Delete(tx, kernel.Transactions, entry.ID)
	return err
}

// add books the part of a payment and returns its size. It books nothing when the month has an earlier
// saved payment or the charge itself, or when the debt was confirmed later than the payment.
func (b book) add(tx *kernel.Tx, s share, payment domain.Transaction, fresh []domain.Transaction) (int64, error) {
	id := repay.ShareID(s.prefix, b.Account.ID, payment.Date)
	if b.Find(id) >= 0 || dateutil.CalendarDayUTC(payment.Date).Before(b.Confirmed) {
		return 0, nil
	}
	if slices.ContainsFunc(b.Rows, func(row domain.Transaction) bool {
		return repay.MonthOf(row.Date) == repay.MonthOf(payment.Date) && b.IsPayment(&row) &&
			!slices.ContainsFunc(fresh, func(f domain.Transaction) bool { return f.ID == row.ID })
	}) {
		return 0, nil
	}
	amount, err := s.of(b, payment)
	if err != nil || amount <= 0 || b.Charged(payment.Date, -amount) {
		return 0, err
	}
	entry := domain.Transaction{
		ID: id, AccountID: b.Account.ID, Date: payment.Date, Desc: s.desc,
		CategoryID: b.category(s), MemberIDs: slices.Clone(payment.MemberIDs),
		Amount: b.Stored(-amount),
	}
	entry = debtsign.Mark(entry, nil, b.Account)
	if err := kernel.Create(tx, kernel.Transactions, entry); err != nil {
		return 0, err
	}
	b.Rows = append(b.Rows, entry)
	return amount, nil
}

// category is the one the household gave the latest of these entries that has one.
func (b book) category(s share) string {
	latest := domain.Transaction{}
	for _, row := range b.Rows {
		if strings.HasPrefix(row.ID, s.prefix) && row.CategoryID != "" && !row.Date.Before(latest.Date) {
			latest = row
		}
	}
	return latest.CategoryID
}
