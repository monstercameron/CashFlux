// SPDX-License-Identifier: MIT

package billmatch

import (
	"slices"
	"testing"
	"time"
)

// A rent of $1,200.00 is due on the 25th. A payment pays one due date, the oldest that is open.
func TestAssignPaysTheOldestOpenDueDate(t *testing.T) {
	const jan, feb, mar, apr, may = time.January, time.February, time.March, time.April, time.May
	rent := func(month time.Month, state State) Occurrence {
		return Occurrence{RecurringID: "rent", DueDate: d(2026, month, 25), Payee: "Rent", CategoryID: "home", AmountMinor: 1200_00, Currency: "USD", State: state}
	}
	pay := func(id string, month time.Month, day int) Txn {
		return Txn{ID: id, Date: d(2026, month, day), Payee: "RENT 04/26", AmountMinor: -1200_00, Currency: "USD"}
	}
	named := func(name string, t Txn) Txn { t.Payee = name; return t }
	transfer := func(t Txn, pays ...string) Txn { t.Payee, t.Transfer, t.Pays = "", true, pays; return t }
	open := []Occurrence{rent(jan, Open), rent(feb, Open), rent(mar, Open), rent(apr, Open), rent(may, Open)}
	paid := []Occurrence{rent(feb, Skipped), rent(mar, Open), rent(apr, Open)}
	for name, c := range map[string]struct {
		occs    []Occurrence
		txns    []Txn
		matched map[string]string
		want    []string
	}{
		"late":                                      {open, []Txn{pay("a", apr, 10)}, nil, []string{"2026-01-25 a"}},
		"two late ones, the later first":            {open, []Txn{pay("b", apr, 11), pay("a", apr, 10)}, nil, []string{"2026-01-25 a", "2026-02-25 b"}},
		"on its day, and one is missing":            {open, []Txn{pay("a", apr, 24)}, nil, []string{"2026-04-25 a"}},
		"twice around its day":                      {paid, []Txn{pay("a", mar, 24), pay("b", mar, 26)}, nil, []string{"2026-03-25 a", "2026-04-25 b"}},
		"twice around one that was skipped":         {paid, []Txn{pay("a", feb, 24), pay("b", feb, 26)}, nil, []string{"2026-02-25 a", "2026-03-25 b"}},
		"twice around one that was marked as paid":  {[]Occurrence{rent(feb, Open), rent(mar, Dealt)}, []Txn{pay("a", mar, 24), pay("b", mar, 26)}, nil, []string{"2026-02-25 a", "2026-03-25 b"}},
		"early, and all before it is paid":          {paid, []Txn{pay("a", mar, 2)}, nil, []string{"2026-03-25 a"}},
		"never two ahead":                           {paid, []Txn{pay("a", mar, 2), pay("b", mar, 3)}, nil, []string{"2026-03-25 a"}},
		"after what is matched":                     {paid, []Txn{pay("b", apr, 3)}, map[string]string{"rent|2026-03-25": "a"}, []string{"2026-04-25 b"}},
		"early, and nobody knows of the one before": {[]Occurrence{rent(feb, Dealt), rent(mar, Open)}, []Txn{pay("a", mar, 2)}, nil, nil},
		"the bank row of what the app booked":       {[]Occurrence{rent(feb, Booked), rent(mar, Open)}, []Txn{pay("a", mar, 2)}, nil, nil},
		"nothing is known from before":              {[]Occurrence{rent(mar, Open)}, []Txn{pay("a", mar, 2)}, nil, nil},
		"more than a month early":                   {[]Occurrence{rent(jan, Skipped), rent(mar, Open)}, []Txn{pay("a", feb, 10)}, nil, nil},
		"another name":                              {open, []Txn{named("Parent club", pay("a", apr, 10))}, nil, nil},
		"another amount":                            {open, []Txn{{ID: "a", Date: d(2026, apr, 10), Payee: "Rent", AmountMinor: -600_00, Currency: "USD"}}, nil, nil},
		"entered for a later day":                   {paid, []Txn{pay("a", apr, 16)}, nil, nil},
		"money that went to another account":        {open, []Txn{transfer(pay("a", apr, 10), "rent"), transfer(pay("b", apr, 10))}, nil, []string{"2026-01-25 a"}},
		"two bills with one name": {append(slices.Clone(open), Occurrence{RecurringID: "other", DueDate: d(2026, mar, 1), Payee: "Rent", AmountMinor: 1200_00, Currency: "USD"}),
			[]Txn{pay("a", apr, 10)}, nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			var got []string
			for _, m := range Assign(c.occs, c.txns, c.matched, d(2026, apr, 12)) {
				got = append(got, m.DueDate.Format(time.DateOnly)+" "+m.TxnID)
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}

	// Somebody said that it is no payment of this bill, and it is not tried for another month of it.
	refused, apart := slices.Clone(open), slices.Clone(open)
	refused[0].NotTxnIDs = []string{"a"}
	for i := range apart {
		apart[i].Apart = true
	}
	for name, occs := range map[string][]Occurrence{"refused": refused, "the bill of a debt": apart} {
		if got := Assign(occs, []Txn{pay("a", apr, 10)}, nil, d(2026, apr, 12)); len(got) != 0 {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestHasName(t *testing.T) {
	for _, c := range []struct {
		text, name string
		want       bool
	}{
		{"RENT  April", "rent", true}, {"Car payment (Marcus)", "car payment", true}, {"Parent club", "rent", false}, {"rental", "rent", false}, {"Card payment", "Car", false},
		{"Rent", "Rent for the flat", false}, {"Rent", " ", false}, {"", "Rent", false}, {"torrent rent", "rent", true}, {"Café Ünal", "ünal", true},
	} {
		if got := HasName(c.text, c.name); got != c.want {
			t.Errorf("%q has %q: %v", c.text, c.name, got)
		}
	}
}
