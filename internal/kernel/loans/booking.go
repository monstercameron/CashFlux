// SPDX-License-Identifier: MIT

package loans

import (
	"maps"
	"slices"
	"strings"
	"time"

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

var (
	interestShare = share{prefix: repay.InterestPrefix, desc: "Interest, estimated", notice: NoticeInterest, of: func(b book, payment domain.Transaction) (int64, error) {
		return b.Interest(payment)
	}}
	includedShare = share{prefix: repay.IncludedPrefix, desc: "Taxes and insurance, estimated", notice: NoticeIncluded, of: func(b book, payment domain.Transaction) (int64, error) {
		return b.Included(payment), nil
	}}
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
			if all, from, ok := termsScope(d.Before, *d.After); ok {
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

// termsScope reports whether an account edit affects booked interest or taxes-and-insurance shares,
// and from which month recalculation should start (all booked months when all is true, or from
// earliestMonth forward for a dated rate change).
func termsScope(before *domain.Account, after domain.Account) (all bool, earliestMonth string, ok bool) {
	if before == nil {
		return false, "", false
	}
	if !before.IsInstallment() ||
		before.OpeningBalance != after.OpeningBalance ||
		before.LiabilitySign != after.LiabilitySign ||
		!equal(before.PaymentIncludes, after.PaymentIncludes) ||
		before.MinPayment != after.MinPayment ||
		!before.BalanceAsOf.Equal(after.BalanceAsOf) ||
		!slices.Equal(before.Reconciliations, after.Reconciliations) {
		return true, "", true
	}
	diffDay, fromStart, changed := domain.FirstRateDiffDay(*before, after)
	if !changed {
		return false, "", false
	}
	if fromStart {
		return true, "", true
	}
	return false, repay.MonthOf(diffDay), true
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
	prefix := s.prefix + b.Account.ID + "-"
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
		case moved && b.Find(repay.ShareID(s.prefix, b.Account.ID, d.Before.Date)) >= 0:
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
	slices.SortFunc(fresh, comparePayment)
	freshByMonth := map[string]domain.Transaction{}
	for _, payment := range fresh {
		m := repay.MonthOf(payment.Date)
		if _, seen := freshByMonth[m]; !seen {
			freshByMonth[m] = payment
		}
	}
	months := b.monthsToProcess(prefix, earliest, recalcAll, freshByMonth)
	total := int64(0)
	for _, month := range months {
		if i := b.Find(prefix + month); i >= 0 {
			if err := b.recalc(tx, s, month, i, directEdited); err != nil {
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

func comparePayment(x, y domain.Transaction) int {
	if c := x.Date.Compare(y.Date); c != 0 {
		return c
	}
	return strings.Compare(x.ID, y.ID)
}

// monthsToProcess returns the chronological union of fresh payment months and existing booked share
// months from earliest forward (or all booked months when recalcAll is set).
func (b book) monthsToProcess(prefix, earliest string, recalcAll bool, freshByMonth map[string]domain.Transaction) []string {
	set := map[string]bool{}
	for m := range freshByMonth {
		set[m] = true
	}
	if recalcAll || earliest != "" {
		for _, row := range b.Rows {
			if month, ok := strings.CutPrefix(row.ID, prefix); ok && (recalcAll || month >= earliest) {
				set[month] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(set))
}

// release takes back the entry of a month in which nothing is paid any more, or for which the
// lender's own charge is on record. One that was matched with a statement, corrected by a person,
// or turned into a transfer stays.
func (b book) release(tx *kernel.Tx, s share, at string) error {
	i := b.Find(s.prefix + b.Account.ID + "-" + at)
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

// recalc updates an existing auto-booked entry so its amount and date match the current running
// balance and payments. Entries that were cleared, corrected by a person, turned into a transfer,
// confirmed earlier, or directly edited by the current command stay as they are. When tx is nil,
// only b.Rows is updated in memory (for PreviewTerms).
func (b book) recalc(tx *kernel.Tx, s share, month string, i int, skip map[string]bool) error {
	entry := b.Rows[i]
	if entry.Cleared || entry.IsTransfer() || entry.ShareSource == domain.ShareByPerson || skip[entry.ID] {
		return nil
	}
	if dateutil.CalendarDayUTC(entry.Date).Before(b.Confirmed) {
		return nil
	}
	payment, ok := b.representative(s, month)
	if !ok || dateutil.CalendarDayUTC(payment.Date).Before(b.Confirmed) {
		return nil
	}
	copied := *b.Book
	copied.Rows = slices.Delete(slices.Clone(b.Rows), i, i+1)
	without := book{&copied}
	amount, err := s.of(without, payment)
	if err != nil {
		return err
	}
	if amount <= 0 || without.Charged(payment.Date, -amount) {
		b.Rows = slices.Delete(b.Rows, i, i+1)
		if tx == nil {
			return nil
		}
		_, err := kernel.Delete(tx, kernel.Transactions, entry.ID)
		return err
	}
	stored := b.Stored(-amount)
	if entry.Amount == stored && entry.Date.Equal(payment.Date) {
		return nil
	}
	updated := entry
	updated.Date = payment.Date
	updated.Amount = stored
	updated = debtsign.Mark(updated, &entry, b.Account)
	if tx != nil {
		if err := kernel.Put(tx, kernel.Transactions, updated); err != nil {
			return err
		}
	}
	b.Rows[i] = updated
	return nil
}

// previewTermsChange simulates the recalculation that changing before to after would perform,
// returning how many booked months change (or are removed) and how much what is owed changes
// (positive = more owed, negative = less owed).
func previewTermsChange(before, after domain.Account, all []domain.Transaction, now time.Time) (int, int64, error) {
	recalcAll, recalcFrom, ok := termsScope(&before, after)
	if !ok {
		return 0, 0, nil
	}
	b := book{repay.NewBook(after, all, now)}
	orig := map[string]int64{}
	for _, row := range b.Rows {
		if strings.HasPrefix(row.ID, repay.InterestPrefix+after.ID+"-") ||
			strings.HasPrefix(row.ID, repay.IncludedPrefix+after.ID+"-") {
			orig[row.ID] = b.Stated(row)
		}
	}
	for _, s := range []share{includedShare, interestShare} {
		prefix := s.prefix + after.ID + "-"
		for _, month := range b.monthsToProcess(prefix, recalcFrom, recalcAll, nil) {
			if i := b.Find(prefix + month); i >= 0 {
				if err := b.recalc(nil, s, month, i, nil); err != nil {
					return 0, 0, err
				}
			}
		}
	}
	changedMonths := map[string]bool{}
	owedDelta := int64(0)
	for id, oldStated := range orig {
		var newStated int64
		if i := b.Find(id); i >= 0 {
			newStated = b.Stated(b.Rows[i])
		}
		if newStated == oldStated {
			continue
		}
		month, ok := strings.CutPrefix(id, repay.InterestPrefix+after.ID+"-")
		if !ok {
			month, _ = strings.CutPrefix(id, repay.IncludedPrefix+after.ID+"-")
		}
		changedMonths[month] = true
		diff, err := money.Sub(oldStated, newStated)
		if err != nil {
			return 0, 0, err
		}
		if owedDelta, err = money.Add(owedDelta, diff); err != nil {
			return 0, 0, err
		}
	}
	return len(changedMonths), owedDelta, nil
}

// hasBookedInterest reports whether accountID already has any booked interest entries.
func hasBookedInterest(accountID string, all []domain.Transaction) bool {
	prefix := repay.InterestPrefix + accountID + "-"
	return slices.ContainsFunc(all, func(row domain.Transaction) bool {
		return row.AccountID == accountID && strings.HasPrefix(row.ID, prefix)
	})
}

// representative returns the payment of month that anchors s: the earliest payment for interest, and the
// earliest qualifying payment (falling back to the earliest payment) for taxes and insurance.
func (b book) representative(s share, month string) (domain.Transaction, bool) {
	var first, qualified domain.Transaction
	hasFirst, hasQualified := false, false
	for _, row := range b.Rows {
		if repay.MonthOf(row.Date) != month || !b.IsPayment(&row) {
			continue
		}
		if !hasFirst || comparePayment(row, first) < 0 {
			first, hasFirst = row, true
		}
		if s.prefix == repay.IncludedPrefix && b.Included(row) > 0 && (!hasQualified || comparePayment(row, qualified) < 0) {
			qualified, hasQualified = row, true
		}
	}
	if hasQualified {
		return qualified, true
	}
	return first, hasFirst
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
