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

type loanShareSpec struct {
	repay.Part
	desc string
}

var loanShareSpecs = []loanShareSpec{
	{Part: repay.IncludedPart, desc: "Taxes and insurance, estimated"},
	{Part: repay.InterestPart, desc: "Interest, estimated"},
}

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
// payment), using the exact same per-loan, per-month IDs and rules as internal/kernel/loans. Each
// booking and release is recorded in Activity.
func repairLoanShares(ds *store.Dataset, touched map[string]map[string]bool, now time.Time) ([]store.RecordChange, error) {
	if len(touched) == 0 {
		return nil, nil
	}
	loans := installmentAccountSet(ds.Accounts)
	if len(loans) == 0 {
		return nil, nil
	}
	var out []store.RecordChange
	paidBy := map[string]string{} // the interest and the payment that it belongs to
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
		for _, spec := range loanShareSpecs {
			for _, month := range months {
				changes, err := repairOneLoanShareMonth(ds, b, acc, spec, month)
				if err != nil {
					return nil, err
				}
				out = append(out, changes...)
				if anchor, ok := b.Anchor(spec.Part, month); ok {
					paidBy[spec.Prefix+acc.ID+"-"+month] = anchor.ID
				}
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

func repairOneLoanShareMonth(ds *store.Dataset, b *repay.Book, acc domain.Account, spec loanShareSpec, month string) ([]store.RecordChange, error) {
	id := spec.Prefix + acc.ID + "-" + month
	anchor, hasPay := b.Anchor(spec.Part, month)
	idx := b.Find(id)
	if hasPay && idx < 0 && !dateutil.CalendarDayUTC(anchor.Date).Before(b.Confirmed) {
		amount, err := spec.Of(b, anchor)
		if err != nil || amount <= 0 || b.Charged(anchor.Date, -amount) {
			return nil, err
		}
		entry := domain.Transaction{
			ID:         id,
			AccountID:  acc.ID,
			Date:       anchor.Date,
			Desc:       spec.desc,
			CategoryID: latestLoanShareCategory(b, spec.Prefix),
			MemberIDs:  slices.Clone(anchor.MemberIDs),
			Amount:     b.Stored(-amount),
		}
		entry = debtsign.Mark(entry, nil, acc)
		raw, err := json.Marshal(entry)
		if err != nil {
			return nil, fmt.Errorf("syncengine: marshal repaired loan share %s: %w", id, err)
		}
		ds.Transactions = append(ds.Transactions, entry)
		b.Rows = append(b.Rows, entry)
		return []store.RecordChange{{Table: transactionTable, ID: id, After: raw}}, nil
	}
	if !hasPay && idx >= 0 {
		entry := b.Rows[idx]
		if entry.Cleared || entry.IsTransfer() || entry.ShareSource == domain.ShareByPerson {
			return nil, nil
		}
		beforeRaw, err := json.Marshal(entry)
		if err != nil {
			return nil, fmt.Errorf("syncengine: marshal removed loan share %s: %w", id, err)
		}
		b.Rows = slices.Delete(b.Rows, idx, idx+1)
		ds.Transactions = slices.DeleteFunc(ds.Transactions, func(tx domain.Transaction) bool { return tx.ID == id })
		return []store.RecordChange{{Table: transactionTable, ID: id, Before: beforeRaw}}, nil
	}
	return nil, nil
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
