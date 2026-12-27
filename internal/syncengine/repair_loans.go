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

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/debtsign"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/store"
)

func changesTouchTransfer(changes []store.RecordChange) bool {
	needle := []byte("transferGroupId")
	for _, c := range changes {
		if c.Table != transactionTable {
			continue
		}
		if bytes.Contains(c.Before, needle) || bytes.Contains(c.After, needle) {
			return true
		}
	}
	return false
}

func installmentAccountSet(accounts []domain.Account) map[string]domain.Account {
	out := map[string]domain.Account{}
	for _, acc := range accounts {
		if acc.IsInstallment() {
			out[acc.ID] = acc
		}
	}
	return out
}

func addLoanMonth(dst map[string]map[string]bool, acctID, month string) {
	if dst[acctID] == nil {
		dst[acctID] = map[string]bool{}
	}
	dst[acctID][month] = true
}

// touchedLoanMonths returns installment-loan months where a payment transfer was added, changed,
// or removed by changes. Hand deletions of interest entries alone are intentionally ignored so
// they are never resurrected.
func touchedLoanMonths(changes []store.RecordChange, accounts []domain.Account) map[string]map[string]bool {
	loans := installmentAccountSet(accounts)
	if len(loans) == 0 {
		return nil
	}
	touched := map[string]map[string]bool{}
	for _, c := range changes {
		if c.Table != transactionTable {
			continue
		}
		for _, raw := range []json.RawMessage{c.Before, c.After} {
			if len(raw) == 0 || string(raw) == "null" {
				continue
			}
			var tx domain.Transaction
			if json.Unmarshal(raw, &tx) != nil || !tx.IsTransfer() {
				continue
			}
			if _, isLoan := loans[tx.AccountID]; isLoan {
				addLoanMonth(touched, tx.AccountID, repay.MonthOf(tx.Date))
			}
		}
	}
	return touched
}

// touchedLoanMonthsFromDatasets returns installment-loan months whose payment transfers differ
// between localDS and serverDS or were touched by localPending.
func touchedLoanMonthsFromDatasets(localDS, serverDS, mergedDS store.Dataset, localPending []store.RecordChange) map[string]map[string]bool {
	loans := installmentAccountSet(mergedDS.Accounts)
	if len(loans) == 0 {
		return nil
	}
	touched := touchedLoanMonths(localPending, mergedDS.Accounts)
	if touched == nil {
		touched = map[string]map[string]bool{}
	}
	byID := make(map[string]domain.Transaction, len(serverDS.Transactions))
	for _, tx := range serverDS.Transactions {
		if tx.IsTransfer() {
			if _, ok := loans[tx.AccountID]; ok {
				byID[tx.ID] = tx
			}
		}
	}
	seen := make(map[string]bool, len(byID))
	for _, tx := range localDS.Transactions {
		if !tx.IsTransfer() {
			continue
		}
		if _, ok := loans[tx.AccountID]; !ok {
			continue
		}
		seen[tx.ID] = true
		other, exists := byID[tx.ID]
		if !exists || !sameLoanTransfer(tx, other) {
			addLoanMonth(touched, tx.AccountID, repay.MonthOf(tx.Date))
			if exists {
				addLoanMonth(touched, other.AccountID, repay.MonthOf(other.Date))
			}
		}
	}
	for id, tx := range byID {
		if !seen[id] {
			addLoanMonth(touched, tx.AccountID, repay.MonthOf(tx.Date))
		}
	}
	return touched
}

func sameLoanTransfer(a, b domain.Transaction) bool {
	return a.AccountID == b.AccountID && a.Amount == b.Amount &&
		dateutil.CalendarDayUTC(a.Date).Equal(dateutil.CalendarDayUTC(b.Date)) &&
		a.TransferGroupID == b.TransferGroupID
}

// repairLoanShares deterministically books missing interest/escrow entries for touched loan months
// that still have a payment (and releases orphaned app-booked entries in touched months with no
// payment), using the rules of repay.Book, as internal/kernel/loans does. Each
// booking and release is recorded in Activity. sides are the entries that each side had before.
func repairLoanShares(ds *store.Dataset, touched map[string]map[string]bool, now time.Time, sides ...[]domain.Transaction) ([]store.RecordChange, error) {
	if len(touched) == 0 {
		return nil, nil
	}
	loans := installmentAccountSet(ds.Accounts)
	if len(loans) == 0 {
		return nil, nil
	}
	var out []store.RecordChange
	paidBy := map[string]string{} // the booked entries and the payments that they belong to
	for _, accID := range slices.Sorted(maps.Keys(touched)) {
		acc, ok := loans[accID]
		if !ok {
			continue
		}
		months := slices.Sorted(maps.Keys(touched[accID]))
		if len(months) == 0 {
			continue
		}
		b := repay.NewBook(acc, ds.Transactions, now)
		save := func(prefix, desc string, booked []repay.Booked, err error) error {
			for _, one := range booked {
				if err != nil {
					return err
				}
				if one.Payment != nil {
					paidBy[one.After.ID] = one.Payment.ID
				}
				var change store.RecordChange
				if change, err = saveLoanShare(ds, b, acc, prefix, desc, one); err == nil {
					out = append(out, change)
				}
			}
			return err
		}
		booked, err := b.RepairIncluded(touched[accID], sides...)
		if err := save(repay.IncludedPrefix, "Taxes and insurance, estimated", booked, err); err != nil {
			return nil, err
		}
		for _, month := range months {
			booked, err := b.RepairInterest(month)
			if err := save(repay.InterestPrefix, "Interest, estimated", booked, err); err != nil {
				return nil, err
			}
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	times, newest := recordTimes(ds.AuditEntries), maxAuditEntryTime(ds.AuditEntries)
	return addRepairEntries(ds, out, func(k RecordKey) time.Time {
		payment, paid := paidBy[k.ID]
		if !paid {
			return newest // the payment is gone, and with it what says when
		}
		last := times[k]
		if at := times[RecordKey{Table: transactionTable, ID: payment}]; at.After(last) {
			last = at
		}
		return last
	})
}

// entriesBefore are the entries as they were before some changes to them.
func entriesBefore(rows []domain.Transaction, changes []store.RecordChange) []domain.Transaction {
	changed := map[string]bool{}
	var out []domain.Transaction
	for _, c := range changes {
		if c.Table != transactionTable || changed[c.ID] {
			continue
		}
		changed[c.ID] = true
		var was domain.Transaction
		if len(c.Before) > 0 && string(c.Before) != "null" && json.Unmarshal(c.Before, &was) == nil {
			out = append(out, was)
		}
	}
	for _, row := range rows {
		if !changed[row.ID] {
			out = append(out, row)
		}
	}
	return out
}

// saveLoanShare puts one thing that the book did to its entries into the merged records.
func saveLoanShare(ds *store.Dataset, b *repay.Book, acc domain.Account, prefix, desc string, booked repay.Booked) (store.RecordChange, error) {
	if booked.After == nil {
		id := booked.Before.ID
		raw, err := json.Marshal(*booked.Before)
		if err != nil {
			return store.RecordChange{}, fmt.Errorf("syncengine: marshal removed loan share %s: %w", id, err)
		}
		ds.Transactions = slices.DeleteFunc(ds.Transactions, func(tx domain.Transaction) bool { return tx.ID == id })
		return store.RecordChange{Table: transactionTable, ID: id, Before: raw}, nil
	}
	entry := *booked.After
	entry.Desc, entry.CategoryID, entry.MemberIDs = desc, latestLoanShareCategory(b, prefix), slices.Clone(booked.Payment.MemberIDs)
	entry = debtsign.Mark(entry, nil, acc)
	raw, err := json.Marshal(entry)
	if err != nil {
		return store.RecordChange{}, fmt.Errorf("syncengine: marshal repaired loan share %s: %w", entry.ID, err)
	}
	ds.Transactions = append(ds.Transactions, entry)
	if i := b.Find(entry.ID); i >= 0 {
		b.Rows[i] = entry
	}
	return store.RecordChange{Table: transactionTable, ID: entry.ID, After: raw}, nil
}

func latestLoanShareCategory(b *repay.Book, prefix string) string {
	var latest domain.Transaction
	for _, row := range b.Rows {
		if strings.HasPrefix(row.ID, prefix) && row.CategoryID != "" && !row.Date.Before(latest.Date) {
			latest = row
		}
	}
	return latest.CategoryID
}
