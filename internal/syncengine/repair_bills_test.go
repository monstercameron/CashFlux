// SPDX-License-Identifier: MIT

package syncengine

import (
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// loanBill is a household with a loan that nothing was booked on, and a bill that may pay it.
func loanBill(hasLoan bool, pays string) store.Dataset {
	ds := household()
	if hasLoan {
		loan := accountOf("car")
		loan.Class, loan.Type = domain.ClassLiability, domain.TypeLoan
		ds.Accounts = append(ds.Accounts, loan)
	}
	ds.Recurring = []domain.Recurring{{ID: "bill", Label: "Car payment", Amount: money.New(-70000, "USD"), Cadence: domain.CadenceMonthly,
		NextDue: time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC), AccountID: "checking", PaysAccountID: pays}}
	return ds
}

// One device deleted a loan while another one linked a bill to it. Whichever way they are put together, no
// bill points to a loan that is not there, and the bill itself stays.
func TestABillNeverPaysALoanThatIsGone(t *testing.T) {
	base, linked, deleted := loanBill(true, ""), loanBill(true, "car"), loanBill(false, "")
	for _, side := range []struct {
		name          string
		local, server store.Dataset
		waiting       []store.RecordChange
	}{
		{"the link is on this device", linked, deleted, changesBetween(t, base, linked)},
		{"the deletion is on this device", deleted, linked, changesBetween(t, base, deleted)},
	} {
		for _, prefer := range []MergePreference{PreferLocal, PreferServer} {
			t.Run(side.name+", prefer "+string(prefer), func(t *testing.T) {
				merged, _, err := MergeDatasets(raw2JSON(t, side.local), raw2JSON(t, side.server), side.waiting, nil, prefer)
				if err != nil {
					t.Fatal(err)
				}
				ds, err := store.Import(merged)
				if err != nil {
					t.Fatal(err)
				}
				if len(ds.Recurring) != 1 {
					t.Fatalf("%d bills", len(ds.Recurring))
				}
				_, there := domain.AccountByID(ds.Accounts, "car")
				if bill := ds.Recurring[0]; bill.PaysAccountID != "" && !there {
					t.Errorf("the bill pays %q, which is gone", bill.PaysAccountID)
				}
			})
		}
	}
}

func TestRepairingABillIsInTheHistoryOnce(t *testing.T) {
	ds := loanBill(false, "car")
	changes, err := repairBillDebts(&ds)
	if err != nil || len(changes) != 2 || ds.Recurring[0].PaysAccountID != "" || ds.Recurring[0].Amount.Amount != -70000 {
		t.Fatalf("%d changes, %+v, %v", len(changes), ds.Recurring, err)
	}
	if !slices.ContainsFunc(ds.AuditEntries, func(e auditlog.Entry) bool { return e.Command == repairCommand && e.EntityID == "bill" }) {
		t.Errorf("no entry: %+v", ds.AuditEntries)
	}
	if again, err := repairBillDebts(&ds); err != nil || len(again) != 0 {
		t.Errorf("repaired again: %d, %v", len(again), err)
	}
	fine := loanBill(true, "car")
	if changes, err := repairBillDebts(&fine); err != nil || len(changes) != 0 || fine.Recurring[0].PaysAccountID != "car" {
		t.Errorf("a good link was changed: %+v, %v", fine.Recurring, err)
	}
	if back, err := store.Import(raw2JSON(t, fine)); err != nil || back.Recurring[0].PaysAccountID != "car" {
		t.Errorf("a file keeps %+v, %v", back.Recurring, err)
	}
	if !changesTouchBillDebts([]store.RecordChange{{Table: accountTable, ID: "car"}}) || changesTouchBillDebts([]store.RecordChange{{Table: transactionTable, ID: "t"}}) {
		t.Error("a deleted account has to be looked at, and a payment has not")
	}
}

// Two devices each found a payment for one due date. The history then says of one command only that it made the
// match that is there, so that both can be undone.
func TestAMatchThatGaveWayLeavesTheHistory(t *testing.T) {
	due := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	first, second, moved := domain.BillLink("rent", due, "p1", due), domain.BillLink("rent", due, "p2", due), domain.BillLink("rent", due, "p3", due)
	made := func(link domain.TxnLink) kernel.Change {
		return kernel.Change{Table: linkTable, ID: link.ID, After: workedJSON(t, link)}
	}
	payment := kernel.Change{Table: transactionTable, ID: "p2", After: workedJSON(t, domain.Transaction{ID: "p2", AccountID: "chk", Amount: money.New(-900_00, "USD")})}
	undo := func(id string, link domain.TxnLink) auditlog.Entry {
		e := entryOf("undo", "history.undo", kernel.Change{Table: linkTable, ID: link.ID, Before: workedJSON(t, link)})
		e.Undoes = []string{id}
		return e
	}
	one, two := entryOf("one", "documents.add", made(first)), entryOf("two", "documents.add", payment, made(second))
	for name, c := range map[string]struct {
		entries []auditlog.Entry
		link    *domain.TxnLink
		left    map[string]int // how many changes the entries still have
	}{
		"the second gave way":      {[]auditlog.Entry{one, two}, &first, map[string]int{"one": 1, "two": 1}},
		"the first gave way":       {[]auditlog.Entry{one, two}, &second, map[string]int{"two": 2}}, // which did nothing else
		"nothing is left of it":    {[]auditlog.Entry{one, two}, nil, map[string]int{"one": 1, "two": 2}},
		"it was undone":            {[]auditlog.Entry{one, two, undo("two", second)}, &first, map[string]int{"one": 1, "two": 1}},
		"somebody went on from it": {[]auditlog.Entry{two, entryOf("join", "duplicates.merge", kernel.Change{Table: linkTable, ID: second.ID, Before: made(second).After, After: made(moved).After})}, &moved, map[string]int{"two": 2, "join": 1}},
		"a person said it":         {[]auditlog.Entry{one, entryOf("two", linkCommand, made(second))}, &first, map[string]int{"one": 1, "two": 1}},
		"an undo brought it back": {[]auditlog.Entry{one, func() auditlog.Entry {
			e := entryOf("two", "history.undo", made(second))
			e.Undoes = []string{"x"}
			return e
		}()}, &first, map[string]int{"one": 1, "two": 1}},
		"the app matched on its own":   {[]auditlog.Entry{one, entryOf("two", "recurring.match", made(second))}, &first, map[string]int{"one": 1}},
		"sync itself changed a record": {[]auditlog.Entry{one, entryOf("two", repairCommand, made(second))}, &first, map[string]int{"one": 1, "two": 1}},
	} {
		ds := household()
		ds.AuditEntries = c.entries
		if c.link != nil {
			ds.TxnLinks = []domain.TxnLink{*c.link}
		}
		changes, err := forgetGivenWay(&ds, nil, c.entries, nil, "")
		if err != nil {
			t.Fatal(err)
		}
		left := map[string]int{}
		for _, e := range ds.AuditEntries {
			left[e.ID] = len(e.Changes)
		}
		if !maps.Equal(left, c.left) {
			t.Errorf("%s: the entries have %v, want %v", name, left, c.left)
		}
		fewer := 0
		for _, e := range c.entries {
			if left[e.ID] != len(e.Changes) {
				fewer++
			}
		}
		if len(changes) != fewer {
			t.Errorf("%s: %d changes for %d entries", name, len(changes), fewer)
		}
		if again, err := forgetGivenWay(&ds, nil, ds.AuditEntries, nil, ""); err != nil || len(again) != 0 {
			t.Errorf("%s: done again: %d, %v", name, len(again), err)
		}
	}
}
