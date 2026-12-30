// SPDX-License-Identifier: MIT

package syncengine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/cancelwatch"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/debtsign"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/store"
)

func installmentAccountSet(accounts []domain.Account) map[string]domain.Account {
	out := map[string]domain.Account{}
	for _, acc := range accounts {
		if acc.IsInstallment() {
			out[acc.ID] = acc
		}
	}
	return out
}

// loanSide is what one side has of a loan, compared with both sides together.
type loanSide struct {
	account        domain.Account
	rows           []domain.Transaction // of the loan
	home           *repay.Household     // bills of this side, for due-date assignment
	changes        []repay.Change       // from this side to both, without the entries that the app books itself
	scope          repay.Scope          // of the terms that are others, and of these entries
	includedMonths map[string]bool      // months with a differing taxes-and-insurance share
	same           bool                 // nothing is another one
}

// loanSideOf compares a loan of one side with the same loan of both together.
func loanSideOf(side store.Dataset, account domain.Account, rows []domain.Transaction) loanSide {
	out := loanSide{account: account, same: true}
	if i := slices.IndexFunc(side.Accounts, func(a domain.Account) bool { return a.ID == account.ID }); i >= 0 {
		out.account = side.Accounts[i]
		if all, from, ok := repay.TermsScope(&out.account, account); ok {
			out.scope, out.same = repay.Scope{All: all, From: from}, false
		}
	}
	before := make(map[string]domain.Transaction)
	for _, row := range side.Transactions {
		if row.AccountID == account.ID {
			out.rows, before[row.ID] = append(out.rows, row), row
		}
	}
	differs := func(c repay.Change) {
		if !repay.AffectsShares(c) {
			return
		}
		out.same = false
		for _, row := range []*domain.Transaction{c.Before, c.After} {
			if row == nil {
				continue
			}
			if !isLoanShare(row.ID) {
				out.changes = append(out.changes, c)
				return
			}
			month := repay.MonthOf(row.Date)
			from := month
			if shareMonth, ok := repay.ShareMonthOf(repay.InterestPrefix, account.ID, row.ID); ok && shareMonth < from {
				from = shareMonth
			} else if shareMonth, ok := repay.ShareMonthOf(repay.IncludedPrefix, account.ID, row.ID); ok && shareMonth < from {
				from = shareMonth
			}
			if out.scope.From == "" || from < out.scope.From {
				out.scope.From = from
			}
			if strings.HasPrefix(row.ID, repay.IncludedPrefix) {
				if out.includedMonths == nil {
					out.includedMonths = map[string]bool{}
				}
				out.includedMonths[month] = true
			}
		}
	}
	for _, row := range rows {
		if was, there := before[row.ID]; there {
			differs(repay.Change{Before: &was, After: &row})
		} else {
			differs(repay.Change{After: &row})
		}
		delete(before, row.ID)
	}
	for _, id := range slices.Sorted(maps.Keys(before)) {
		was := before[id]
		differs(repay.Change{Before: &was})
	}
	return out
}

// months returns the months in which a payment is another one.
func (l loanSide) months() map[string]bool {
	out := map[string]bool{}
	for _, c := range l.changes {
		for _, row := range []*domain.Transaction{c.Before, c.After} {
			if row != nil && row.IsTransfer() {
				out[repay.MonthOf(row.Date)] = true
			}
		}
	}
	return out
}

// deletionsTakenBack are the entries that the app books next to a payment of a loan and that somebody deleted by
// themselves and brought back with an Undo.
func deletionsTakenBack(entries []auditlog.Entry) map[string]bool {
	trail := auditlog.NewTrail(entries)
	back, stands := map[string]bool{}, map[string]bool{}
	for _, e := range entries {
		if !slices.ContainsFunc(e.Changes, func(c auditlog.RecordChange) bool { return c.Table == transactionTable && !isLoanShare(c.ID) }) {
			for _, c := range e.Changes {
				if c.Table == transactionTable && c.Removed() && !e.IsUndo() {
					if trail.InForce(e) {
						stands[c.ID] = true
					} else {
						back[c.ID] = true
					}
				}
			}
		}
	}
	maps.DeleteFunc(back, func(id string, _ bool) bool { return stands[id] })
	return back
}

// payingHousehold is the household whose bills ask for the payments of a loan, so that taxes and insurance are booked for the
// due date that a payment is for, as in the kernel. It is nil for a loan without them.
func payingHousehold(ds *store.Dataset, loan domain.Account, now time.Time) (*repay.Household, error) {
	if !repay.HasIncluded(loan) && loan.DueDayOfMonth <= 0 {
		return nil, nil
	}
	byID := make(map[string]domain.Transaction, len(ds.Transactions))
	rows := map[string][]domain.Transaction{}
	for _, row := range ds.Transactions {
		byID[row.ID] = row
		rows[row.AccountID] = append(rows[row.AccountID], row)
	}
	dates, err := kernelread.DueDatesOf(ds.KV[bills.PaidKey], ds.TxnLinks, func(key string) (bool, error) {
		_, booked := ds.KV[key]
		return booked, nil
	}, func(id string) (domain.Transaction, bool, error) {
		row, there := byID[id]
		return row, there, nil
	})
	if err != nil {
		return nil, err
	}
	home := repay.Household{Accounts: slices.DeleteFunc(slices.Clone(ds.Accounts), func(a domain.Account) bool { return a.Archived }),
		Items: cancelwatch.Mark(ds.Recurring, ds.SubscriptionCancellations), Rates: kernelread.Rates(ds.Settings),
		Rows: func(accountID string) []domain.Transaction { return rows[accountID] }, Today: dateutil.CalendarDayUTC(now), Now: now, Dealt: dates.Settled,
		DealtOn: func(billID string, due time.Time) (time.Time, error) { return dates.SettledOn(billID, due, now) }}
	return &home, nil
}

// repairLoans works out the interest, taxes and insurance of loans anew after the payments of both sides came
// together, by the rules of repay.Book, as internal/kernel/loans does for a command. What is missing for a payment is
// booked, what belongs to none goes, and the interest of a month counts what the other side paid before it.
// When one side had everything already, only what is missing or left over changes. Each entry is recorded in Activity.
func repairLoans(ds *store.Dataset, now time.Time, sides ...store.Dataset) ([]store.RecordChange, error) {
	loans := installmentAccountSet(ds.Accounts)
	var out []store.RecordChange
	back := deletionsTakenBack(ds.AuditEntries)
	paidBy := map[string]string{} // the booked entries and the payments that they belong to
	for _, id := range slices.Sorted(maps.Keys(loans)) {
		account, b := loans[id], repay.NewBook(loans[id], ds.Transactions, now)
		var compared []loanSide
		touched, complete := map[string]bool{}, false
		for _, side := range sides {
			one := loanSideOf(side, account, b.Rows)
			maps.Copy(touched, one.months())
			compared, complete = append(compared, one), complete || one.same
		}
		if len(touched) == 0 && (complete || len(compared) == 0) {
			continue
		}
		home, err := payingHousehold(ds, account, now)
		if err != nil {
			return nil, fmt.Errorf("syncengine: bills of loan %s: %w", id, err)
		}
		b.AskedBy(home)
		for i := range compared {
			sideHome, err := payingHousehold(&sides[i], compared[i].account, now)
			if err != nil {
				return nil, fmt.Errorf("syncengine: bills of loan %s: %w", id, err)
			}
			compared[i].home = sideHome
		}
		save := func(prefix string, booked []repay.Booked, err error) error {
			for _, one := range booked {
				if err != nil {
					return err
				}
				if one.Payment != nil {
					paidBy[one.After.ID] = one.Payment.ID
				}
				var change store.RecordChange
				if change, err = saveLoanShare(ds, b, account, prefix, one); err == nil {
					out = append(out, change)
				}
			}
			return err
		}
		if err := repairOneLoan(b, compared, touched, back, complete, now, save); err != nil {
			return nil, fmt.Errorf("syncengine: interest of loan %s: %w", id, err)
		}
	}
	out = slices.DeleteFunc(flatten(out), func(c store.RecordChange) bool { return bytes.Equal(c.Before, c.After) })
	if len(out) == 0 {
		return nil, nil
	}
	times, newest := recordTimes(ds.AuditEntries), maxAuditEntryTime(ds.AuditEntries)
	return addRepairEntries(ds, out, func(k RecordKey) time.Time {
		payment, paid := paidBy[k.ID]
		if !paid {
			return newest // the payment is gone, or an earlier one is another
		}
		last := times[k]
		if at := times[RecordKey{Table: transactionTable, ID: payment}]; at.After(last) {
			last = at
		}
		return last
	})
}

func repairOneLoan(b *repay.Book, sides []loanSide, touched, back map[string]bool, complete bool, now time.Time, save func(prefix string, booked []repay.Booked, err error) error) error {
	var rows [][]domain.Transaction
	var books []*repay.Book
	includedTouched := maps.Clone(touched)
	for _, side := range sides {
		rows, books = append(rows, side.rows), append(books, repay.NewBook(side.account, side.rows, now).AskedBy(side.home))
		maps.Copy(includedTouched, side.includedMonths)
	}
	if err := b.LeavesOut(touched, back, books...); err != nil {
		return err
	}
	booked, err := b.RepairIncluded(includedTouched, rows...)
	if err := save(repay.IncludedPrefix, booked, err); err != nil {
		return err
	}
	scope, err := b.AsItIs()
	if err != nil {
		return err
	}
	var interest []repay.Booked
	for _, month := range slices.Sorted(maps.Keys(touched)) {
		booked, err := b.RepairInterest(month)
		if err := save(repay.InterestPrefix, booked, err); err != nil {
			return err
		}
		interest = append(interest, booked...)
	}
	if complete {
		return nil
	}
	for _, side := range sides {
		booked, err := b.Follow(repay.InterestPart, side.changes, side.scope)
		if err := save(repay.InterestPrefix, booked, err); err != nil {
			return err
		}
		interest = append(interest, booked...)
	}
	return b.Again(nil, scope, interest, func(part repay.Part, booked []repay.Booked) error { return save(part.Prefix, booked, nil) })
}

// interestAnew works out the booked interest of every loan from the first of these months on. In the months
// themselves it goes when nothing is paid there any more.
func interestAnew(ds *store.Dataset, now time.Time, months []string) error {
	if len(months) == 0 {
		return nil
	}
	loans := installmentAccountSet(ds.Accounts)
	for _, id := range slices.Sorted(maps.Keys(loans)) {
		b := repay.NewBook(loans[id], ds.Transactions, now)
		if home, err := payingHousehold(ds, loans[id], now); err != nil {
			return fmt.Errorf("syncengine: bills of loan %s: %w", id, err)
		} else {
			b.AskedBy(home)
		}
		var booked []repay.Booked
		for _, month := range slices.Compact(slices.Sorted(slices.Values(months))) {
			if _, paid := b.Anchor(month); !paid {
				booked = append(booked, b.Release(repay.InterestPart, month)...)
			}
		}
		followed, err := b.Follow(repay.InterestPart, nil, repay.Scope{From: slices.Min(months)})
		for _, one := range append(booked, followed...) {
			if err == nil {
				_, err = saveLoanShare(ds, b, loans[id], repay.InterestPrefix, one)
			}
		}
		if err != nil {
			return fmt.Errorf("syncengine: interest of loan %s: %w", id, err)
		}
	}
	return nil
}

// saveLoanShare puts one thing that the book did to its entries into the merged records.
func saveLoanShare(ds *store.Dataset, b *repay.Book, account domain.Account, prefix string, booked repay.Booked) (change store.RecordChange, err error) {
	id := ""
	if booked.Before != nil {
		id = booked.Before.ID
		if change.Before, err = json.Marshal(*booked.Before); err != nil {
			return change, fmt.Errorf("marshal loan share %s: %w", id, err)
		}
	}
	if booked.After != nil {
		entry := *booked.After
		id = entry.ID
		if booked.Before == nil {
			entry.Desc, entry.MemberIDs = shareDesc[prefix], slices.Clone(booked.Payment.MemberIDs)
			if !entry.HasSplits() {
				entry.CategoryID = b.ShareCategory(prefix)
			}
		}
		entry = debtsign.Mark(entry, booked.Before, account)
		if change.After, err = json.Marshal(entry); err != nil {
			return change, fmt.Errorf("marshal loan share %s: %w", id, err)
		}
		if i := b.Find(id); i >= 0 {
			b.Rows[i] = entry
		}
	}
	change.Table, change.ID = transactionTable, id
	return change, putRecord(ds, RecordKey{Table: transactionTable, ID: id}, change.After)
}

// shareDesc is what the entries are called, as in internal/kernel/loans.
var shareDesc = map[string]string{
	repay.InterestPrefix: "Interest, estimated",
	repay.IncludedPrefix: "Taxes and insurance, estimated",
}
