// SPDX-License-Identifier: MIT

package dedupe

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

// Reason says how the entries of a group came to be there.
type Reason string

// The reasons of a group that is likely: two entries on one day that came in two ways, or two that files
// booked for one line of the bank, on any days. BillDays can be likely as well.
const (
	TypedAndFile Reason = "typedAndFile"
	TwoFiles     Reason = "twoFiles"
	BillAndFile  Reason = "billAndFile"
	BillAndTyped Reason = "billAndTyped"
	Assistant    Reason = "assistant"
)

// The reasons of a group whose entries may all be real.
const (
	// Matched means that the bank listed each of them on one statement.
	Matched Reason = "matched"
	// Bills means that each of them paid a bill of its own.
	Bills           Reason = "bills"
	Transfers       Reason = "transfers"
	TransferAndFile Reason = "transferAndFile"
	// Days is an entry from a file and one that is not, on two days. BillDays is the same with one
	// that a bill added, also when only the names differ. It is likely when both have the same name and
	// no other due date of the bill can explain the one from the file.
	Days     Reason = "days"
	BillDays Reason = "billDays"
	// OtherName is one that somebody wrote down and one from a file with another name. BillTyped is one that a bill
	// added and one that somebody wrote down, with two names or on two days.
	OtherName Reason = "otherName"
	BillTyped Reason = "billTyped"
	SameFile  Reason = "sameFile"
	Typed     Reason = "typed"
	// Mixed is three or more that did not all come the same way.
	Mixed   Reason = "mixed"
	Unknown Reason = "unknown"
)

// FromFile reports whether a transaction is on a file of a bank: it came from one, or was merged with
// an entry that did. A scanned receipt is no such file.
func FromFile(t domain.Transaction) bool {
	return t.Source == domain.TxnSourceImported || t.SourceDocID != "" && t.Source != domain.TxnSourceScanned
}

// onlyFile reports whether nothing but a file knows of a transaction, so that an entry somebody wrote
// down can be the same payment.
func onlyFile(t domain.Transaction) bool {
	return FromFile(t) && (t.Source == domain.TxnSourceImported || t.Source == "")
}

// waits reports whether the bank's own entry for a transaction may still come, on another day.
func waits(t domain.Transaction) bool { return !FromFile(t) && t.Source != "" }

// byBill reports whether a bill added a transaction that is not on a file yet.
func byBill(t domain.Transaction) bool { return waits(t) && t.Source == domain.TxnSourceRecurring }

// came says how entries that look the same came to be there, and whether they are probably one payment.
func came(entries []Entry) (Reason, bool) {
	count := map[domain.TxnSource]int{}
	files := map[string]bool{}
	scanned := 0
	for _, e := range entries {
		source := e.From.Source
		if source == domain.TxnSourceScanned {
			scanned++
		}
		if FromFile(e.From) || e.From.SourceDocID != "" {
			source = domain.TxnSourceImported
			files[e.From.SourceDocID] = true
		}
		count[source]++
	}
	file, typed := count[domain.TxnSourceImported], count[domain.TxnSourceManual]
	bill, assistant := count[domain.TxnSourceRecurring], count[domain.TxnSourceAssistant]
	switch {
	case typed == len(entries):
		return Typed, false
	case scanned == len(entries):
		return Unknown, false
	case file == len(entries) && len(files) == 1 && !files[""]:
		return SameFile, false
	case len(entries) > 2 && (len(count) > 1 || len(files) > 1):
		return Mixed, false
	case len(entries) > 2:
		return Unknown, false
	case len(files) == 2:
		return TwoFiles, true
	case file+typed+bill+assistant < 2:
		return Unknown, false
	case assistant == 1:
		return Assistant, true
	case file == 1 && typed == 1:
		return TypedAndFile, true
	case file == 1 && bill == 1:
		return BillAndFile, true
	case bill == 1 && typed == 1:
		return BillAndTyped, true
	}
	return Unknown, false
}

// paid is the due date of a bill that a transaction paid. A payment that somebody moved to another day
// keeps the due date it had before.
type paid struct {
	item string
	due  time.Time
}

// ofOneBill reports whether an entry that a bill added and one of a file on another day are probably one
// payment: the first paid a due date, the second has the same name and paid none, and no other payment
// of that bill is due within Near days of it.
func (f *finder) ofOneBill(pair []int) bool {
	bill, file := pair[0], pair[1]
	if !byBill(f.entries[bill].From) {
		bill, file = file, bill
	}
	due, ok := f.bills[f.entries[bill].ID()]
	item, known := f.items[due.item]
	if _, other := f.bills[f.entries[file].ID()]; !ok || !known || other || f.called(bill) != f.called(file) {
		return false
	}
	day := dayOf(f.entries[file].From)
	first, last := day.AddDate(0, 0, -Near), day.AddDate(0, 0, Near)
	for _, other := range item.Payments(first, last.AddDate(0, 0, 1).Add(-time.Nanosecond)) {
		if !dateutil.CalendarDayUTC(other.Scheduled).Equal(due.due) {
			return false
		}
	}
	// The rhythm may have been another one then, but what was paid is known.
	for _, other := range f.bills {
		on := item.DayOf(other.due)
		if other.item == due.item && !other.due.Equal(due.due) && !on.Before(first) && !on.After(last) {
			return false
		}
	}
	return true
}

// ownBills reports whether each entry paid a due date of its own.
func (f *finder) ownBills(entries []Entry) bool {
	seen := map[paid]bool{}
	for _, e := range entries {
		for _, t := range e.Rows() {
			if due, ok := f.bills[t.ID]; ok {
				seen[due] = true
			}
		}
	}
	return len(seen) >= len(entries)
}

// statement returns the day of the statement that all entries were matched with, on one of their
// accounts, or zero.
func (f *finder) statement(entries []Entry) time.Time {
	for _, first := range entries[0].Rows() {
		day := MatchedOn(f.accounts[first.AccountID], first)
		if !day.IsZero() && !slices.ContainsFunc(entries[1:], func(e Entry) bool {
			return !slices.ContainsFunc(e.Rows(), func(t domain.Transaction) bool {
				return t.AccountID == first.AccountID && MatchedOn(f.accounts[t.AccountID], t).Equal(day)
			})
		}) {
			return day
		}
	}
	return time.Time{}
}

// MatchedOn returns the day of the first statement of the account that a transaction was matched with,
// or zero.
func MatchedOn(account domain.Account, t domain.Transaction) time.Time {
	var first time.Time
	for _, match := range account.Reconciliations {
		if t.AccountID == account.ID && reconcile.Covers(match, t) && !t.ClearedAt.After(match.At) &&
			(first.IsZero() || match.Through().Before(first)) {
			first = match.Through()
		}
	}
	return first
}
