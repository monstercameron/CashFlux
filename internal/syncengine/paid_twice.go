// SPDX-License-Identifier: MIT

package syncengine

import (
	"cmp"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// PaidTwice is a due date of a bill that one device booked and that somebody paid by hand on another one.
type PaidTwice struct {
	Bill string // its id
	Name string
	Due  time.Time // as the bill names it
	What Twice
	// Amount is what was moved, for SpareTwice and RunGone. Then Name is the account that it came from, and Due the day.
	Amount money.Money
}

// Twice says what became of the two payments.
type Twice string

const (
	// OwnGone means that the payment that the app had booked by itself is gone.
	OwnGone Twice = "gone"
	// OwnLess means that it is only what is left to pay now.
	OwnLess Twice = "less"
	// BothStay means that people made both, with Pay and by hand. Duplicates lists them.
	BothStay Twice = "both"
	// SpareTwice means that two sides moved spare money for different months without knowing of each other.
	SpareTwice Twice = "spare"
	// RunGone means that two sides made the same transfer by themselves, and that this one of the two is gone.
	RunGone Twice = "run"
	// StatementOpen is no payment: a match with a statement is open again, because one side changed or removed one of its
	// entries. Name is the account, and Due the day of the statement.
	StatementOpen Twice = "statement"
	// AccountBack is no payment either: one side changed the currency or the kind of an account, and it is again what it
	// was, because the other side recorded something on it. Name is the account, and there is no Due.
	AccountBack Twice = "account"
	// AccountParted is no payment either: both sides recorded something on an account, each in another currency, and
	// what one of them recorded is on this new account now. There is no Due.
	AccountParted Twice = "parted"
	// CategoryBack is no payment either: one side made a category one for income or for spending, and it is again what it
	// was, because the other side used it for the opposite. Or the other side put this one into it, and it is of the same
	// kind now. Name is the category, and there is no Due.
	CategoryBack Twice = "category"
)

// told is a PaidTwice with the name of its bill.
func (b booking) told(ds *store.Dataset, what Twice) PaidTwice {
	out := PaidTwice{Bill: b.bill, Due: b.due, What: what}
	for _, item := range ds.Recurring {
		if item.ID == b.bill {
			out.Name = item.Label
		}
	}
	return out
}

// RepairsIn returns the entries that a sync wrote into the history, of changes from another device.
func RepairsIn(changes []store.RecordChange) []auditlog.Entry {
	all, _ := parseAddedAudits(lastChanges(changes))
	return slices.DeleteFunc(all, func(e auditlog.Entry) bool { return e.Command != repairCommand })
}

// ToldIn finds everything that a sync did on another device and that people here have to hear of too. entries are what
// arrived of the history, and ds is what the household is with them.
func ToldIn(entries []auditlog.Entry, ds *store.Dataset) []PaidTwice {
	return slices.Concat(PaidTwiceIn(entries, ds), SpareTwiceIn(entries, ds), StatementsOpenedIn(entries), TurnedBackIn(entries), PartedIn(entries), KindsBackIn(entries))
}

// PaidTwiceIn finds in the entries of the history that came from another device what giveWay did there. ds is
// what the household is with them. A payment of a loan with Pay that stays next to another one is only known to the device
// that put both together, for nothing changed.
func PaidTwiceIn(entries []auditlog.Entry, ds *store.Dataset) []PaidTwice {
	var out []PaidTwice
	for _, e := range entries {
		if e.Command != repairCommand {
			continue
		}
		for _, c := range e.Changes {
			if bill, due, booked := bills.BookedOf(c.ID); booked && c.Table == valueTable && !c.Added() {
				b := booking{bill: bill, due: due}
				if _, there := ds.KV[b.key()]; !there && c.Removed() {
					out = append(out, b.told(ds, OwnGone))
				} else if there && !c.Removed() {
					out = append(out, b.told(ds, OwnLess))
				}
			} else if isBillMatch(RecordKey{Table: c.Table, ID: c.ID}) && c.Removed() {
				for _, item := range ds.Recurring {
					due, of := dueOfLink(c.ID, item)
					if b := bookingIn(ds, item.ID, due); of && len(b.rows) > 0 {
						out = append(out, b.told(ds, BothStay))
					}
				}
			}
		}
	}
	return inOrder(out)
}

// dueOfLink returns the due date in the id of a match of a bill, and false for one of another bill.
func dueOfLink(id string, item domain.Recurring) (time.Time, bool) {
	start := domain.BillLinkPrefix + item.ID + "|"
	if len(id) <= len(start) || id[:len(start)] != start {
		return time.Time{}, false
	}
	due, err := time.Parse(time.DateOnly, id[len(start):])
	return due, err == nil
}

// inOrder sorts what is told and leaves out what is there twice.
func inOrder(all []PaidTwice) []PaidTwice {
	slices.SortStableFunc(all, func(a, b PaidTwice) int {
		return cmp.Or(a.Due.Compare(b.Due), cmp.Compare(a.Name, b.Name), cmp.Compare(a.Bill, b.Bill))
	})
	return slices.CompactFunc(all, func(a, b PaidTwice) bool { return a.Bill == b.Bill && a.Due.Equal(b.Due) })
}
