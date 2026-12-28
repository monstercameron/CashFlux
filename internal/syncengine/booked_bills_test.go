// SPDX-License-Identifier: MIT

package syncengine

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	transfers "github.com/monstercameron/CashFlux/internal/transfer"
)

// rentHome is a household with a bill, and what commands made of it one after another.
type rentHome struct {
	next int               // the day in March on which the bill is due next
	paid map[string]int64  // the list of what is paid
	made map[string]string // booked payments and the notes about them
	did  []auditlog.Entry
}

func marchDay(day int) time.Time { return time.Date(2026, 3, day, 0, 0, 0, 0, time.UTC) }

func (h rentHome) bill() domain.Recurring {
	return domain.Recurring{ID: "rent", Label: "Rent", AccountID: "checking", Amount: money.New(-900_00, "USD"), Cadence: domain.CadenceDaily, NextDue: marchDay(h.next)}
}

// post books every day up to one, at an hour of the clock of the device.
func (h rentHome) post(t *testing.T, id string, upTo, at int) rentHome {
	t.Helper()
	out := rentHome{next: upTo + 1, paid: maps.Clone(h.paid), made: maps.Clone(h.made)}
	var changes []kernel.Change
	for day := h.next; day <= upTo; day++ {
		due := marchDay(day)
		row := domain.Transaction{ID: transfers.RowID(bills.BookingID("rent", due), "transaction"), AccountID: "checking", Date: due, Amount: money.New(-900_00, "USD")}
		text, note := string(workedJSON(t, row)), workedJSON(t, "booked "+due.Format(time.DateOnly))
		out.made[transactionTable+"/"+row.ID], out.made[valueTable+"/"+bills.BookedKey("rent", due)] = text, string(note)
		out.paid[domain.OccurrenceKey(bills.RecurringBill("rent"), due)] = due.Unix()
		changes = append(changes, kernel.Change{Table: transactionTable, ID: row.ID, After: json.RawMessage(text)},
			kernel.Change{Table: valueTable, ID: bills.BookedKey("rent", due), After: note})
	}
	changes = append(changes, kernel.Change{Table: recurringTable, ID: "rent", Before: workedJSON(t, h.bill()), After: workedJSON(t, out.bill())},
		kernel.Change{Table: valueTable, ID: bills.PaidKey, Before: h.list(t), After: out.list(t)})
	e := entryOf(id, postCommand, changes...)
	e.At = marchDay(20).Add(time.Duration(at) * time.Hour)
	out.did = append(slices.Clone(h.did), e)
	return out
}

func (h rentHome) text(t *testing.T) string {
	if len(h.paid) == 0 {
		return ""
	}
	return string(workedJSON(t, h.paid))
}

func (h rentHome) list(t *testing.T) json.RawMessage {
	if len(h.paid) == 0 {
		return nil
	}
	return workedJSON(t, h.text(t))
}

// Two devices book the same bill, up to every day and with every order of their clocks, in one step or in two. The
// commands of the one that comes second say afterwards what one device would have written: each goes on from what
// the one before it left, down to the first of all, and they are in this order.
func TestOwnBookingsGoOnFromThoseOfTheOthers(t *testing.T) {
	const last = 5
	start := rentHome{next: 1, paid: map[string]int64{}, made: map[string]string{}}
	checked := 0
	for theirs := 1; theirs <= last; theirs++ {
		for first := 1; first <= last; first++ {
			for second := first; second <= last; second++ {
				for clock := range 5 {
					name := fmt.Sprintf("they up to %d, we up to %d and %d, clock %d", theirs, first, second, clock)
					there := start.post(t, "theirs", theirs, 2)
					here := start.post(t, "one", first, clock)
					if second > first {
						here = here.post(t, "two", second, clock+1)
					}
					both := rentHome{next: max(there.next, here.next), paid: maps.Clone(there.paid)}
					maps.Copy(both.paid, here.paid)
					ds := household()
					ds.Recurring = []domain.Recurring{both.bill()}
					ds.KV = map[string]string{bills.PaidKey: both.text(t)}
					ds.AuditEntries = slices.Concat(there.did, here.did)
					changes, err := forgetPostings(&ds, here.did, there.did, there.text(t))
					if err != nil {
						t.Fatal(err)
					}
					if slices.ContainsFunc(changes, func(c store.RecordChange) bool { return c.ID == "theirs" }) {
						t.Fatalf("%s: the command that is on the server was corrected", name)
					}
					// Back from the end, the newest first.
					entries := slices.Clone(ds.AuditEntries)
					auditlog.Sort(entries)
					next, list := kernel.Describe([]kernel.Change{{Table: recurringTable, ID: "rent", After: workedJSON(t, both.bill())}})[0].After,
						kernel.Describe([]kernel.Change{{Table: valueTable, ID: bills.PaidKey, After: both.list(t)}})[0].After
					made := map[string]int{}
					for _, e := range entries {
						for _, c := range e.Changes {
							switch {
							case c.Table == recurringTable:
								if c.After != next {
									t.Fatalf("%s: %s leaves another bill than the next one found", name, e.ID)
								}
								next = c.Before
							case c.ID == bills.PaidKey:
								if c.After != list {
									t.Fatalf("%s: %s leaves another list than the next one found", name, e.ID)
								}
								list = c.Before
							default:
								made[c.Table+"/"+c.ID]++
							}
						}
					}
					if next != there.did[0].Changes[2*theirs].Before || list != "" {
						t.Fatalf("%s: the commands do not go back to the beginning", name)
					}
					if days := both.next - 1; len(made) != 2*days {
						t.Fatalf("%s: the commands booked %d records for %d days", name, len(made), days)
					}
					for k, n := range made {
						if n != 1 {
							t.Fatalf("%s: %d commands say that they made %s", name, n, k)
						}
					}
					if again, err := forgetPostings(&ds, nil, ds.AuditEntries, ds.KV[bills.PaidKey]); err != nil || len(again) > 0 {
						t.Fatalf("%s: done again: %d, %v", name, len(again), err)
					}
					checked++
				}
			}
		}
	}
	if checked != last*last*(last+1)/2*5 {
		t.Errorf("%d were checked", checked)
	}
}

// A bill that the others did not touch stays as it is, also when somebody set its date back and the app moved it on.
func TestBillThatNobodyElseBookedStaysAsItIs(t *testing.T) {
	start := rentHome{next: 1, paid: map[string]int64{}, made: map[string]string{}}
	first := start.post(t, "first", 5, 0)
	moved := entryOf("again", postCommand, kernel.Change{Table: recurringTable, ID: "rent", Before: workedJSON(t, start.bill()), After: workedJSON(t, rentHome{next: 3}.bill())})
	moved.At = first.did[0].At.Add(time.Hour)
	others := entryOf("others", postCommand, kernel.Change{Table: valueTable, ID: bills.BookedKey("water", marchDay(1)), After: workedJSON(t, "booked")})
	ds := household()
	ds.KV = map[string]string{bills.PaidKey: first.text(t)}
	ds.AuditEntries = []auditlog.Entry{first.did[0], moved, others}
	changes, err := forgetPostings(&ds, []auditlog.Entry{first.did[0], moved}, []auditlog.Entry{others}, "")
	if err != nil || len(changes) > 0 || len(ds.AuditEntries) != 3 {
		t.Errorf("%d changes and %d entries, %v", len(changes), len(ds.AuditEntries), err)
	}
}

// The others booked the same days and did not move the bill, for its date was there already. Then only this device
// says that it moved.
func TestOthersBookedWithoutMovingTheBill(t *testing.T) {
	start := rentHome{next: 1, paid: map[string]int64{}, made: map[string]string{}}
	here, there := start.post(t, "here", 3, 1), start.post(t, "there", 3, 0)
	stayed := there.did[0]
	stayed.Changes = slices.DeleteFunc(slices.Clone(stayed.Changes), func(c auditlog.RecordChange) bool { return c.Table == recurringTable })
	ds := household()
	ds.KV = map[string]string{bills.PaidKey: here.text(t)}
	ds.AuditEntries = []auditlog.Entry{stayed, here.did[0]}
	if _, err := forgetPostings(&ds, here.did, []auditlog.Entry{stayed}, there.text(t)); err != nil {
		t.Fatal(err)
	}
	if len(ds.AuditEntries) != 2 || len(ds.AuditEntries[1].Changes) != 1 || !sameTransition(ds.AuditEntries[1].Changes[0], here.did[0].Changes[6]) {
		t.Errorf("the entries are %+v", ds.AuditEntries)
	}
}

// An entry of more than 90 days ago has no values any more, so it does not say to which date it moved the bill. When the
// others booked the same, it goes like a newer one. When it booked more than they did, it still says that it moved it.
func TestOldBookingThatTheOthersDidToo(t *testing.T) {
	start := rentHome{next: 1, paid: map[string]int64{}, made: map[string]string{}}
	there := start.post(t, "there", 3, 0)
	for upTo, moves := range map[int]int{3: 1, 4: 2} {
		here := start.post(t, "here", upTo, 1)
		old := here.did[0].WithoutValues()
		ds := household()
		ds.Recurring = []domain.Recurring{here.bill()}
		ds.KV = map[string]string{bills.PaidKey: here.text(t)}
		ds.AuditEntries = []auditlog.Entry{there.did[0], old}
		if _, err := forgetPostings(&ds, []auditlog.Entry{old}, there.did, there.text(t)); err != nil {
			t.Fatal(err)
		}
		moved := 0
		for _, e := range ds.AuditEntries {
			if slices.ContainsFunc(e.Changes, func(c auditlog.RecordChange) bool { return c.Table == recurringTable }) {
				moved++
			}
		}
		if moved != moves || len(ds.AuditEntries) != moves {
			t.Errorf("booked up to %d: %d of %d commands say that they moved the bill, want %d", upTo, moved, len(ds.AuditEntries), moves)
		}
	}
}

// Combine both names a booking as dropped only when something goes with it.
func TestBookingsThatStayAreNotNamedAsDropped(t *testing.T) {
	start := rentHome{next: 1, paid: map[string]int64{}, made: map[string]string{}}
	mine := start.post(t, "mine", 2, 0).did[0]
	entry := func(id string) RecordKey { return RecordKey{Table: auditLogTable, ID: id} }
	for _, c := range []struct {
		name   string
		theirs int
		choice map[RecordKey]MergePreference
		named  bool
	}{
		{"they booked the same", 2, map[RecordKey]MergePreference{entry("mine"): PreferServer}, false},
		{"they booked more", 3, map[RecordKey]MergePreference{entry("mine"): PreferServer}, false},
		{"they booked less", 1, map[RecordKey]MergePreference{entry("mine"): PreferServer}, true},
		{"theirs goes as well", 3, map[RecordKey]MergePreference{entry("mine"): PreferServer, entry("theirs"): PreferLocal}, true},
	} {
		theirs := start.post(t, "theirs", c.theirs, 0).did
		left := withoutBookedElsewhere([]auditlog.Entry{mine}, c.choice, []auditlog.Entry{mine}, []auditlog.Entry{mine}, theirs)
		if named := len(left) == 1; named != c.named {
			t.Errorf("%s: named %v", c.name, named)
		}
	}
}

// Another device dropped a command from the server and booked the same itself. The command does not come back next to
// that one, although this device had sent it long ago.
func TestDroppedBookingDoesNotComeBackNextToAnother(t *testing.T) {
	start := rentHome{next: 1, paid: map[string]int64{}, made: map[string]string{}}
	sent, theirs := start.post(t, "sent", 2, 0), start.post(t, "theirs", 2, 1)
	home := func(entries ...auditlog.Entry) store.Dataset {
		ds := household()
		ds.Recurring = []domain.Recurring{sent.bill()}
		ds.KV = map[string]string{bills.PaidKey: sent.text(t)}
		ds.AuditEntries = entries
		return ds
	}
	edit := entryOf("edit", "accounts.edit", kernel.Change{Table: accountTable, ID: "checking", Before: workedJSON(t, "a"), After: workedJSON(t, "b")})
	raw := workedJSON(t, edit)
	merged := home(sent.did[0], theirs.did[0], edit)
	_, _, err := repairPostMerge(&merged, home(sent.did[0], edit), home(theirs.did[0]), []store.RecordChange{{Table: auditLogTable, ID: "edit", After: raw}}, marchDay(21))
	if err != nil {
		t.Fatal(err)
	}
	var left []string
	for _, e := range merged.AuditEntries {
		left = append(left, e.ID)
	}
	if !slices.Equal(left, []string{"theirs", "edit"}) {
		t.Errorf("the history has %v", left)
	}
}
