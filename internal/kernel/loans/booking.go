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
// (#561). A payment that is new gets them, one that moves to another month takes them along, and with
// the last payment of a month they go. Whenever an earlier payment, charge or loan term changes,
// booked entries from the earliest affected month forward are recalculated so each month matches the
// running principal balance. Payments that were saved before this was so are left alone. The rules are
// modeled in formal/loans/LoanInterest.tla.
func bookShares(tx *kernel.Tx) error {
	deltas, err := kernel.Deltas(tx, kernel.Transactions)
	if err != nil {
		return err
	}
	acctDeltas, err := kernel.Deltas(tx, kernel.Accounts)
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
	type recalcScope struct {
		all  bool
		from string
	}
	scopes := map[string]recalcScope{}
	for _, d := range acctDeltas {
		if d.After != nil && d.After.IsInstallment() {
			if all, from, ok := repay.TermsScope(d.Before, *d.After); ok {
				scopes[d.After.ID] = recalcScope{all: all, from: from}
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
		sc := scopes[id]
		if err := b.update(tx, touched[id], sc.all, sc.from); err != nil {
			return err
		}
	}
	return nil
}

// update brings included shares and interest up to date for one loan. Included shares run first so
// interest sees updated escrow entries in earlier months; notices still report interest before escrow.
func (b book) update(tx *kernel.Tx, deltas []kernel.Delta[domain.Transaction], recalcAll bool, recalcFrom string) error {
	includedTotal, err := b.follow(tx, includedShare, deltas, recalcAll, recalcFrom)
	if err != nil {
		return err
	}
	interestTotal, err := b.follow(tx, interestShare, deltas, recalcAll, recalcFrom)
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
func (b book) follow(tx *kernel.Tx, s share, deltas []kernel.Delta[domain.Transaction], recalcAll bool, recalcFrom string) (int64, error) {
	prefix := s.Prefix + b.Account.ID + "-"
	var fresh []domain.Transaction
	left := map[string]bool{}
	directEdited := map[string]bool{}
	earliest := recalcFrom
	noteMonth := func(m string) {
		if m != "" && (earliest == "" || m < earliest) {
			earliest = m
		}
	}
	for _, d := range deltas {
		before, after := b.IsPayment(d.Before), b.IsPayment(d.After)
		moved := before && after && repay.MonthOf(d.Before.Date) != repay.MonthOf(d.After.Date)
		switch {
		case after && (d.Before == nil || d.Before.AccountID != b.Account.ID):
			fresh = append(fresh, *d.After)
		case moved && b.Find(repay.ShareID(s.Prefix, b.Account.ID, d.Before.Date)) >= 0:
			fresh = append(fresh, *d.After)
		}
		if before && (!after || moved) {
			left[repay.MonthOf(d.Before.Date)] = true
		}
		if d.After != nil && b.IsCharge(*d.After) {
			left[repay.MonthOf(d.After.Date)] = true
		}
		restored, err := b.markPersonShare(tx, d, prefix)
		if err != nil {
			return 0, err
		}
		if !restored && d.After != nil && d.After.AccountID == b.Account.ID && strings.HasPrefix(d.After.ID, prefix) {
			directEdited[d.After.ID] = true
		}
		if affectsShares(d) {
			if d.Before != nil && d.Before.AccountID == b.Account.ID {
				noteMonth(repay.MonthOf(d.Before.Date))
			}
			if d.After != nil && d.After.AccountID == b.Account.ID {
				noteMonth(repay.MonthOf(d.After.Date))
			}
		}
	}
	for _, at := range slices.Sorted(maps.Keys(left)) {
		if err := b.release(tx, s, at); err != nil {
			return 0, err
		}
	}
	slices.SortFunc(fresh, repay.ComparePayments)
	freshByMonth := map[string]domain.Transaction{}
	for _, payment := range fresh {
		m := repay.MonthOf(payment.Date)
		if _, seen := freshByMonth[m]; !seen {
			freshByMonth[m] = payment
		}
	}
	months := slices.AppendSeq(b.PartMonths(s.Part, earliest, recalcAll), maps.Keys(freshByMonth))
	slices.Sort(months)
	months = slices.Compact(months)
	total := int64(0)
	for _, month := range months {
		if b.Find(prefix+month) >= 0 {
			if err := b.recalc(tx, s, month, directEdited); err != nil {
				return 0, err
			}
			continue
		}
		payment, ok := freshByMonth[month]
		if !ok {
			continue
		}
		amount, err := b.add(tx, s, payment, fresh)
		if err != nil {
			return 0, err
		}
		if total, err = money.Add(total, amount); err != nil {
			return 0, err
		}
	}
	return total, nil
}

// affectsShares reports whether a transaction edit can change loan interest or escrow amounts.
// Edits that change neither amount, calendar day, account, transfer/checkpoint status nor share
// source recalculate nothing.
func affectsShares(d kernel.Delta[domain.Transaction]) bool {
	if d.Before == nil || d.After == nil {
		return true
	}
	return d.Before.Amount != d.After.Amount ||
		!dateutil.CalendarDayUTC(d.Before.Date).Equal(dateutil.CalendarDayUTC(d.After.Date)) ||
		d.Before.AccountID != d.After.AccountID ||
		d.Before.IsTransfer() != d.After.IsTransfer() ||
		d.Before.IsBalanceCheckpoint() != d.After.IsBalanceCheckpoint() ||
		d.Before.ShareSource != d.After.ShareSource
}

// markPersonShare stamps ShareByPerson on a loan share entry whose amount was edited by a person,
// and reports whether the edit instead cleared ShareByPerson back to ShareByApp.
func (b book) markPersonShare(tx *kernel.Tx, d kernel.Delta[domain.Transaction], prefix string) (bool, error) {
	if d.After == nil || d.After.AccountID != b.Account.ID || !strings.HasPrefix(d.After.ID, prefix) {
		return false, nil
	}
	if d.Before != nil && d.Before.ShareSource == domain.ShareByPerson && d.After.ShareSource == domain.ShareByApp {
		return true, nil
	}
	if d.Before != nil && d.Before.Amount != d.After.Amount && d.After.ShareSource != domain.ShareByPerson {
		updated := *d.After
		updated.ShareSource = domain.ShareByPerson
		if err := kernel.Put(tx, kernel.Transactions, updated); err != nil {
			return false, err
		}
		if idx := b.Find(updated.ID); idx >= 0 {
			b.Rows[idx] = updated
		}
	}
	return false, nil
}

// release takes back the entry of a month in which nothing is paid any more, or for which the
// lender's own charge is on record. One that was matched with a statement, corrected by a person,
// or turned into a transfer stays.
func (b book) release(tx *kernel.Tx, s share, at string) error {
	i := b.Find(s.Prefix + b.Account.ID + "-" + at)
	if i < 0 || b.Rows[i].Cleared || b.Rows[i].IsTransfer() || b.Rows[i].ShareSource == domain.ShareByPerson {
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

// recalc brings an entry that the app booked up to date. One that the command itself edited, as in
// skip, stays as it is.
func (b book) recalc(tx *kernel.Tx, s share, month string, skip map[string]bool) error {
	if skip[s.Prefix+b.Account.ID+"-"+month] {
		return nil
	}
	before, after, err := b.Restate(s.Part, month)
	switch {
	case err != nil || before == nil:
		return err
	case after == nil:
		_, err := kernel.Delete(tx, kernel.Transactions, before.ID)
		return err
	}
	updated := debtsign.Mark(*after, before, b.Account)
	b.Rows[b.Find(updated.ID)] = updated
	return kernel.Put(tx, kernel.Transactions, updated)
}

// add books the part of a payment and returns its size. It books nothing when the month has an earlier
// saved payment or the charge itself, or when the debt was confirmed later than the payment.
func (b book) add(tx *kernel.Tx, s share, payment domain.Transaction, fresh []domain.Transaction) (int64, error) {
	id := repay.ShareID(s.Prefix, b.Account.ID, payment.Date)
	if b.Find(id) >= 0 || dateutil.CalendarDayUTC(payment.Date).Before(b.Confirmed) {
		return 0, nil
	}
	if slices.ContainsFunc(b.Rows, func(row domain.Transaction) bool {
		return repay.MonthOf(row.Date) == repay.MonthOf(payment.Date) && b.IsPayment(&row) &&
			!slices.ContainsFunc(fresh, func(f domain.Transaction) bool { return f.ID == row.ID })
	}) {
		return 0, nil
	}
	amount, err := s.Of(b.Book, payment)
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
		if strings.HasPrefix(row.ID, s.Prefix) && row.CategoryID != "" && !row.Date.Before(latest.Date) {
			latest = row
		}
	}
	return latest.CategoryID
}
