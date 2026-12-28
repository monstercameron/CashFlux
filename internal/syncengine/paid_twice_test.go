// SPDX-License-Identifier: MIT

package syncengine

import (
	"fmt"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	transfers "github.com/monstercameron/CashFlux/internal/transfer"
)

// A device that did not put the two sides together reads in the history of the one that did what became of a bill that
// was paid twice.
func TestTheHistorySaysWhatGaveWay(t *testing.T) {
	due := marchDay(5)
	key, link := bills.BookedKey("rent", due), domain.BillLinkPrefix+domain.OccurrenceKey("rent", due)
	booked := map[string]string{key: `"booked"`}
	row := domain.Transaction{ID: transfers.RowID(bills.BookingID("rent", due), "transaction"), AccountID: "checking", Date: due, Amount: money.New(-900_00, "USD")}
	of := func(command, table, id, before, after string) auditlog.Entry {
		return auditlog.Entry{ID: "e", Command: command, Changes: auditlog.Changes{{Table: table, ID: id, Before: before, After: after}}}
	}
	for name, c := range map[string]struct {
		entry auditlog.Entry
		kv    map[string]string
		rows  []domain.Transaction
		want  string
	}{
		"the booking is gone":             {of(repairCommand, valueTable, key, "a", ""), nil, nil, "Rent 5 gone"},
		"the booking is less":             {of(repairCommand, valueTable, key, "a", "b"), booked, []domain.Transaction{row}, "Rent 5 less"},
		"both are there":                  {of(repairCommand, linkTable, link, "a", ""), booked, []domain.Transaction{row}, "Rent 5 both"},
		"it was gone, and is there again": {of(repairCommand, valueTable, key, "a", ""), booked, []domain.Transaction{row}, ""},
		"it was less, and is gone now":    {of(repairCommand, valueTable, key, "a", "b"), nil, nil, ""},
		"only the match is gone":          {of(repairCommand, linkTable, link, "a", ""), nil, nil, ""},
		"a new booking":                   {of(repairCommand, valueTable, key, "", "a"), booked, []domain.Transaction{row}, ""},
		"somebody undid it":               {of("history.undo", valueTable, key, "a", ""), nil, nil, ""},
		"another value":                   {of(repairCommand, valueTable, bills.PaidKey, "a", "b"), nil, nil, ""},
	} {
		ds := household()
		ds.Recurring = []domain.Recurring{{ID: "rent", Label: "Rent"}, {ID: "ren", Label: "Another"}}
		ds.KV, ds.Transactions = c.kv, c.rows
		got := ""
		for _, x := range PaidTwiceIn([]auditlog.Entry{c.entry, c.entry}, &ds) {
			got += fmt.Sprintf("%s %d %s", x.Name, x.Due.Day(), x.What)
		}
		if got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// Nothing is booked again when no payment of the other side can be the one for the bill.
func TestABookingOnlyLooksAtPaymentsLikeIt(t *testing.T) {
	usd := func(id, account string, cents int64) domain.Transaction {
		return domain.Transaction{ID: id, AccountID: account, Amount: money.New(cents, "USD")}
	}
	moves := func(row domain.Transaction, to string) domain.Transaction { row.TransferAccountID = to; return row }
	spends := booking{bill: "rent", due: marchDay(5), rows: []domain.Transaction{usd("own", "checking", -900_00)}}
	pays := booking{bill: "car", due: marchDay(5), rows: []domain.Transaction{moves(usd("out", "checking", -400_00), "loan"), moves(usd("in", "loan", 400_00), "checking")}}
	euro := usd("t", "checking", 0)
	euro.Amount = money.New(-900_00, "EUR")
	linked := store.Dataset{TxnLinks: []domain.TxnLink{domain.BillLink("rent", marchDay(5), "t", marchDay(5))}}
	for name, c := range map[string]struct {
		booking booking
		ds      store.Dataset
		paid    domain.Transaction
		want    bool
	}{
		"as much":                          {spends, store.Dataset{}, usd("t", "wallet", -890_00), true},
		"much less":                        {spends, store.Dataset{}, usd("t", "checking", -100_00), false},
		"much less, but linked":            {spends, linked, usd("t", "checking", -100_00), true},
		"another currency":                 {spends, store.Dataset{}, euro, false},
		"a part for the same debt":         {pays, store.Dataset{}, moves(usd("t", "checking", -50_00), "loan"), true},
		"a part from elsewhere":            {pays, store.Dataset{}, moves(usd("t", "loan", 50_00), "savings"), true},
		"to another account of the family": {pays, store.Dataset{}, moves(usd("t", "checking", -50_00), "savings"), false},
	} {
		if got := c.booking.maybePaidBy(&c.ds, map[string]domain.Transaction{"t": c.paid}); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
	if (booking{}).size() != 0 || !slices.Equal(pays.rowIDs()[:1], []string{transfers.RowID(bills.BookingID("car", marchDay(5)), "transaction")}) {
		t.Error("a booking without rows has no size, and its rows have the ids of the kernel")
	}
}
