// SPDX-License-Identifier: MIT

package syncengine

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/store"
	transfers "github.com/monstercameron/CashFlux/internal/transfer"
)

// One device books a bill on its day while somebody enters that payment on another one, or reads it from a file. On
// one device that already has the payment, the bill is not booked, or only what is left of it. So after a sync the
// app books its bills again on what both sides have, and its own booking gives way to what a person entered. When a
// person pressed Pay, both payments stay, for only people can say whether it was paid twice; they are told.
// formal/workflows/SyncGivesWay.tla has the rule, and TestABillThatThreeDevicesPaid of internal/websync walks through it.

// payCommand is the one with which a person pays a bill.
const payCommand = "recurring.pay"

// booking is a due date that one side booked and that is still as it was booked.
type booking struct {
	bill   string
	due    time.Time
	rows   []domain.Transaction
	person bool // somebody pressed Pay, or changed the payment since
}

func (b booking) key() string { return bills.BookedKey(b.bill, b.due) }

// size is what the booking took from the account that pays, or zero without one.
func (b booking) size() int64 {
	for _, row := range b.rows {
		if row.Amount.IsNegative() {
			return row.Amount.Amount
		}
	}
	return 0
}

// gaveWay is what giveWay found.
type gaveWay struct {
	gone  map[RecordKey]bool // the payments that are not there any more
	twice []PaidTwice        // for people
}

// giveWay takes the bookings of the app out of ds that the other side paid by hand, and makes smaller what is only left
// to pay. own and others are what only one of the sides did.
func giveWay(ds *store.Dataset, own, others []auditlog.Entry, stays func(id string) bool) (changes []store.RecordChange, out gaveWay, err error) {
	out.gone = map[RecordKey]bool{}
	for _, side := range [][2][]auditlog.Entry{{own, others}, {others, own}} {
		booked, paid := side[0], side[1]
		back, err := pressedSince(ds, booked, paid, stays)
		if err != nil {
			return nil, out, err
		}
		changes = append(changes, back...)
		if !slices.ContainsFunc(booked, postsBills) {
			continue
		}
		staying := func(entries []auditlog.Entry) []auditlog.Entry {
			return slices.DeleteFunc(slices.Clone(entries), func(e auditlog.Entry) bool { return !stays(e.ID) })
		}
		entered := enteredBy(ds, staying(paid))
		if len(entered) == 0 {
			continue
		}
		candidates, err := bookingsOf(ds, staying(booked), entered)
		if err != nil {
			return nil, out, err
		}
		if len(candidates) == 0 {
			continue
		}
		at := maxAuditEntryTime(slices.Concat(own, others))
		with, err := bookAgain(*ds, candidates, nil, at)
		if err != nil {
			return nil, out, err
		}
		without, err := bookAgain(*ds, candidates, entered, at)
		if err != nil {
			return nil, out, err
		}
		for _, b := range candidates {
			alone, rest := bookingIn(&without, b.bill, b.due).size(), bookingIn(&with, b.bill, b.due)
			if alone == 0 || rest.size() <= alone { // both are below zero
				continue // it is not what the other side paid that makes a difference
			}
			switch {
			case !b.person && rest.size() == 0:
				out.twice = append(out.twice, b.told(ds, OwnGone))
			case !b.person:
				out.twice = append(out.twice, b.told(ds, OwnLess))
			case rest.size() == 0:
				out.twice = append(out.twice, b.told(ds, BothStay))
			}
			made, err := b.giveWayTo(ds, &with, rest)
			if err != nil {
				return nil, out, err
			}
			changes = append(changes, made...)
			for _, c := range made {
				if c.Table == transactionTable && c.After == nil {
					out.gone[RecordKey{Table: c.Table, ID: c.ID}] = true
				}
			}
		}
	}
	out.twice = inOrder(out.twice)
	if len(changes) == 0 {
		return nil, out, nil
	}
	newest := maxAuditEntryTime(ds.AuditEntries)
	changes, err = addRepairEntries(ds, sortedChanges(store.CoalesceChanges(changes)), func(RecordKey) time.Time { return newest })
	return changes, out, err
}

// pressedSince puts back a booking of the app that had given way already, when it turns out that somebody pressed Pay
// for the same due date in the meantime. pressed are the commands of this person's side, and met those of the side on which
// it gave way.
func pressedSince(ds *store.Dataset, pressed, met []auditlog.Entry, stays func(id string) bool) (changes []store.RecordChange, err error) {
	removed := map[RecordKey]json.RawMessage{}
	for _, e := range met {
		for _, c := range e.Changes {
			if e.Command == repairCommand && c.Removed() && len(c.Record) > 0 {
				removed[RecordKey{Table: c.Table, ID: c.ID}] = c.Record
			}
		}
	}
	if len(removed) == 0 {
		return nil, nil
	}
	var pays []auditlog.Entry
	for _, e := range pressed {
		if e.Command == payCommand && stays(e.ID) {
			pays = append(pays, e)
		}
	}
	for bill, all := range postingsOf(pays) {
		for _, p := range all {
			for _, due := range p.days {
				k := RecordKey{Table: valueTable, ID: bills.BookedKey(bill, due)}
				if _, there := ds.KV[k.ID]; there || removed[k] == nil {
					continue
				}
				var receipt string
				if err := json.Unmarshal(removed[k], &receipt); err != nil {
					return nil, fmt.Errorf("syncengine: read %s: %w", k.ID, err)
				}
				ds.KV = maps.Clone(ds.KV)
				ds.KV[k.ID] = receipt
				changes = append(changes, store.RecordChange{Table: k.Table, ID: k.ID, After: removed[k]})
				for _, k := range bookingKeys(bill, due)[1:] {
					if removed[k] == nil {
						continue
					}
					var row domain.Transaction
					if err := json.Unmarshal(removed[k], &row); err != nil {
						return nil, fmt.Errorf("syncengine: read %s: %w", k.ID, err)
					}
					ds.Transactions = append(slices.Clone(ds.Transactions), row)
					changes = append(changes, store.RecordChange{Table: k.Table, ID: k.ID, After: removed[k]})
				}
			}
		}
	}
	return changes, nil
}

// enteredBy returns the payments that these commands entered or changed, and that are none of a bill that the app booked.
func enteredBy(ds *store.Dataset, entries []auditlog.Entry) map[string]domain.Transaction {
	touched := map[string]bool{}
	for _, e := range entries {
		if IsUpkeep(e.Command) {
			continue
		}
		for _, c := range e.Changes {
			if c.Table == transactionTable && !c.Removed() && !isLoanShare(c.ID) {
				touched[c.ID] = true
			}
		}
	}
	out := map[string]domain.Transaction{}
	if len(touched) == 0 {
		return out
	}
	for _, t := range ds.Transactions {
		if touched[t.ID] && t.Source != domain.TxnSourceRecurring && !t.IsBalanceCheckpoint() && (t.Amount.IsNegative() || t.IsTransfer()) {
			out[t.ID] = t
		}
	}
	return out
}

// bookingsOf returns what these commands booked and is still there, as far as one of the payments in entered can be for it:
// one that is linked to the due date, or one with a similar amount, or one to the same debt.
func bookingsOf(ds *store.Dataset, entries []auditlog.Entry, entered map[string]domain.Transaction) ([]booking, error) {
	var out []booking
	made := map[RecordKey]string{}
	seen := map[string]bool{}
	for bill, all := range postingsOf(entries) {
		for _, p := range all {
			for _, due := range p.days {
				b := bookingIn(ds, bill, due)
				if seen[b.key()] || b.size() == 0 || !b.maybePaidBy(ds, entered) {
					continue
				}
				seen[b.key()] = true
				for _, row := range b.rows {
					k := RecordKey{Table: transactionTable, ID: row.ID}
					made[k] = p.made[k]
				}
				out = append(out, b)
			}
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	now, err := contentsOf(ds, made)
	if err != nil {
		return nil, err
	}
	pressed, linked := map[string]bool{}, map[string]bool{}
	for _, e := range ds.AuditEntries {
		if e.Command == repairCommand && len(e.Changes) == 0 { // see alsoPressed
			pressed[e.EntityID] = true
		} else if e.Command == payCommand {
			for _, c := range e.Changes {
				pressed[c.ID] = pressed[c.ID] || c.Table == valueTable
			}
		}
	}
	for _, link := range ds.TxnLinks {
		for _, id := range link.TxnIDs {
			linked[id] = true
		}
	}
	for i, b := range out {
		out[i].person = pressed[b.key()] || slices.ContainsFunc(b.rows, func(row domain.Transaction) bool {
			k := RecordKey{Table: transactionTable, ID: row.ID}
			return linked[row.ID] || made[k] != now[k]
		})
	}
	slices.SortFunc(out, func(a, b booking) int { return a.due.Compare(b.due) })
	return out, nil
}

// bookingIn returns the booking of a due date as it is in ds. It has no rows when the app does not remember it.
func bookingIn(ds *store.Dataset, bill string, due time.Time) booking {
	b := booking{bill: bill, due: due}
	if _, there := ds.KV[b.key()]; !there {
		return b
	}
	ids := b.rowIDs()
	for _, t := range ds.Transactions {
		if slices.Contains(ids, t.ID) {
			b.rows = append(b.rows, t)
		}
	}
	return b
}

func (b booking) rowIDs() []string {
	id := bills.BookingID(b.bill, b.due)
	return []string{transfers.RowID(id, "transaction"), transfers.RowID(id, "out"), transfers.RowID(id, "in")}
}

func (b booking) linkID() string { return domain.BillLinkPrefix + billmatch.Key(b.bill, b.due) }

// maybePaidBy is a quick no for almost every payment: bookAgain, which knows, reads the whole household.
func (b booking) maybePaidBy(ds *store.Dataset, entered map[string]domain.Transaction) bool {
	for _, link := range ds.TxnLinks {
		if _, by := entered[link.Primary()]; by && link.ID == b.linkID() {
			return true
		}
	}
	for _, t := range entered {
		for _, row := range b.rows {
			if row.IsTransfer() && t.AccountID == row.AccountID && t.IsTransfer() && t.TransferAccountID == row.TransferAccountID {
				return true
			}
			if row.IsTransfer() && t.IsTransfer() && t.Amount.IsPositive() && row.Amount.IsPositive() && t.AccountID == row.AccountID {
				return true
			}
			if row.Amount.IsNegative() && t.Amount.Currency == row.Amount.Currency && billmatch.CloseAmount(row.Amount.Amount, t.Amount.Amount) {
				return true
			}
		}
	}
	return false
}

// bookAgain returns the household after the app matched payments and booked its bills, as if it had not booked these
// yet. Without the payments in left out, it says what the app books when nobody entered them.
func bookAgain(ds store.Dataset, bookings []booking, leftOut map[string]domain.Transaction, at time.Time) (store.Dataset, error) {
	out := map[string]bool{}
	first := map[string]time.Time{}
	marks, readable := parseJSONObject(ds.KV[bills.PaidKey])
	if !readable {
		return ds, fmt.Errorf("syncengine: read which bills are paid")
	}
	marks, ds.KV = maps.Clone(marks), maps.Clone(ds.KV)
	for _, b := range bookings {
		for _, id := range b.rowIDs() {
			out[id] = true
		}
		delete(ds.KV, b.key())
		delete(marks, domain.OccurrenceKey(bills.RecurringBill(b.bill), b.due))
		if was, there := first[b.bill]; !there || b.due.Before(was) {
			first[b.bill] = b.due
		}
		if day := b.due.Add(36 * time.Hour); at.Before(day) {
			at = day // the clock of the device that booked it was ahead
		}
	}
	raw, err := json.Marshal(marks)
	if err != nil {
		return ds, fmt.Errorf("syncengine: write which bills are paid: %w", err)
	}
	ds.KV[bills.PaidKey] = string(raw)
	ds.Transactions = slices.DeleteFunc(slices.Clone(ds.Transactions), func(t domain.Transaction) bool {
		_, without := leftOut[t.ID]
		return out[t.ID] || without
	})
	ds.TxnLinks = slices.DeleteFunc(slices.Clone(ds.TxnLinks), func(link domain.TxnLink) bool {
		_, without := leftOut[link.Primary()]
		return without
	})
	ds.Recurring = slices.Clone(ds.Recurring)
	for i, item := range ds.Recurring {
		due, booked := first[item.ID]
		if !booked {
			continue
		}
		if due.Before(item.NextDue) {
			item = kernelread.ByDay(item).DueOn(due)
		}
		item.Autopost = true // also when it is one that a person pays with Pay
		ds.Recurring[i] = item
	}
	// The history says which bookings somebody took back. Nobody took back these.
	ds.AuditEntries = slices.DeleteFunc(slices.Clone(ds.AuditEntries), func(e auditlog.Entry) bool {
		return !postsBills(e) || slices.ContainsFunc(bookings, func(b booking) bool {
			return slices.ContainsFunc(e.Changes, func(c auditlog.RecordChange) bool { return c.ID == b.key() })
		})
	})
	ds.Documents, ds.Artifacts, ds.Conversations, ds.WorkflowRuns = nil, nil, nil, nil

	db, err := store.NewMemory()
	if err != nil {
		return ds, fmt.Errorf("syncengine: open a store to book bills again: %w", err)
	}
	defer db.Close()
	if err := db.Load(ds); err != nil {
		return ds, fmt.Errorf("syncengine: load the household to book bills again: %w", err)
	}
	host := &upkeep{db: db, at: at}
	k, err := kernel.New(kernel.Config{Storage: host, Clock: host, Identity: host})
	if err != nil {
		return ds, err
	}
	area := recurring.New(k)
	if _, err := area.Match(context.Background()); err != nil {
		return ds, fmt.Errorf("syncengine: match payments again: %w", err)
	}
	if _, err := area.PostDue(context.Background()); err != nil {
		return ds, fmt.Errorf("syncengine: book bills again: %w", err)
	}
	return db.Snapshot()
}

// giveWayTo makes ds what it is with a booking that is only rest, which can be nothing. again is the household in which
// that was found out. A booking of a person stays, and then no other payment is the one for its due date.
func (b booking) giveWayTo(ds, again *store.Dataset, rest booking) ([]store.RecordChange, error) {
	var out []store.RecordChange
	put := func(table, id string, before, after any) error {
		c, err := changeOf(table, id, before, after)
		out = append(out, c)
		return err
	}
	at := slices.IndexFunc(ds.TxnLinks, func(l domain.TxnLink) bool { return l.ID == b.linkID() })
	if b.person {
		if at < 0 {
			return nil, nil
		}
		err := put(linkTable, b.linkID(), ds.TxnLinks[at], nil)
		ds.TxnLinks = slices.Delete(slices.Clone(ds.TxnLinks), at, at+1)
		return out, err
	}
	next := map[string]domain.Transaction{}
	for _, row := range rest.rows {
		next[row.ID] = row
	}
	var rows []domain.Transaction
	for _, t := range ds.Transactions {
		if !slices.Contains(b.rowIDs(), t.ID) {
			rows = append(rows, t)
			continue
		}
		var err error
		if row, stays := next[t.ID]; stays {
			rows, err = append(rows, row), put(transactionTable, t.ID, t, row)
		} else {
			err = put(transactionTable, t.ID, t, nil)
		}
		if err != nil {
			return nil, err
		}
	}
	ds.Transactions, ds.KV = rows, maps.Clone(ds.KV)
	if len(rest.rows) > 0 {
		err := put(valueTable, b.key(), ds.KV[b.key()], again.KV[b.key()])
		ds.KV[b.key()] = again.KV[b.key()]
		return out, err
	}
	if err := put(valueTable, b.key(), ds.KV[b.key()], nil); err != nil {
		return nil, err
	}
	delete(ds.KV, b.key())
	marks, readable := parseJSONObject(ds.KV[bills.PaidKey])
	if mark := domain.OccurrenceKey(bills.RecurringBill(b.bill), b.due); readable && marks[mark] != nil {
		delete(marks, mark)
		raw, err := json.Marshal(marks)
		if err != nil {
			return nil, fmt.Errorf("syncengine: write which bills are paid: %w", err)
		}
		if err := put(valueTable, bills.PaidKey, ds.KV[bills.PaidKey], string(raw)); err != nil {
			return nil, err
		}
		ds.KV[bills.PaidKey] = string(raw)
	}
	if i := slices.IndexFunc(again.TxnLinks, func(l domain.TxnLink) bool { return l.ID == b.linkID() }); i >= 0 && at < 0 {
		if err := put(linkTable, b.linkID(), nil, again.TxnLinks[i]); err != nil {
			return nil, err
		}
		ds.TxnLinks = append(slices.Clone(ds.TxnLinks), again.TxnLinks[i])
	}
	return out, nil
}
