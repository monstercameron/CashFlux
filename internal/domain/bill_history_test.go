// SPDX-License-Identifier: MIT

package domain

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
)

func on(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }

// known answers what became of due days. A day that is in neither list is open.
type known struct{ paid, skipped []time.Time }

func (k known) became(due time.Time) (Dealing, error) {
	switch {
	case slices.ContainsFunc(k.paid, due.Equal):
		return DuePaid, nil
	case slices.ContainsFunc(k.skipped, due.Equal):
		return DueSkipped, nil
	}
	return DueOpen, nil
}

// changed returns a bill after a change on a day, with its history.
func changed(t *testing.T, before Recurring, today time.Time, k known, change func(*Recurring)) Recurring {
	t.Helper()
	after := before
	after.ID = "bill"
	change(&after)
	after, err := after.KeepHistory(before, today, k.became)
	if err != nil {
		t.Fatal(err)
	}
	return after
}

// insurance is $600.00 a year, added on January 2 and due on June 20 for the first time.
func insurance(t *testing.T) Recurring {
	return changed(t, Recurring{}, on(1, 2), known{}, func(r *Recurring) {
		*r = Recurring{ID: "bill", Amount: money.New(-600_00, "USD"), Cadence: CadenceYearly, NextDue: on(6, 20), SmoothIntoBudgets: true,
			CategoryID: "home", AccountID: "chk", CreatedAt: on(1, 2)}
	})
}

// A bill that nobody puts money aside for has its categories and accounts in the history too.
func TestABillKeepsItsCategoryAndAccount(t *testing.T) {
	bill := Recurring{ID: "bill", CategoryID: "transport", AccountID: "alice", CreatedAt: on(1, 1), Cadence: CadenceMonthly, NextDue: on(3, 20)}
	moved := changed(t, bill, on(3, 18), known{}, func(r *Recurring) { r.CategoryID = "home" })
	if before, after := moved.ForHistoryOn(on(3, 17)), moved.ForHistoryOn(on(3, 18)); before.CategoryID != "transport" || after.CategoryID != "home" {
		t.Errorf("%q until March 17, then %q", before.CategoryID, after.CategoryID)
	}
	again := changed(t, moved, on(3, 18), known{}, func(r *Recurring) { r.CategoryID = "food" })
	if len(again.History) != 1 || again.ForHistoryOn(on(3, 17)).CategoryID != "transport" {
		t.Errorf("a second change on the same day keeps %+v", again.History)
	}
	if back := changed(t, again, on(3, 18), known{}, func(r *Recurring) { r.CategoryID = "transport" }); back.History != nil {
		t.Errorf("taken back on the same day, it keeps %+v", back.History)
	}
	account := changed(t, bill, on(3, 18), known{}, func(r *Recurring) { r.AccountID = "bob" })
	if before, after := account.ForHistoryOn(on(2, 10)), account.ForHistoryOn(on(3, 18)); before.AccountID != "alice" || after.AccountID != "bob" {
		t.Errorf("paid from %q, then from %q", before.AccountID, after.AccountID)
	}
	bill.CreatedAt = on(3, 18)
	if first := changed(t, bill, on(3, 18), known{}, func(r *Recurring) { r.CategoryID = "home" }); first.History != nil {
		t.Errorf("changed on the day it was added, it keeps %+v", first.History)
	}
	bill.CreatedAt = time.Time{} // as in older files
	if old := changed(t, bill, on(3, 18), known{}, func(r *Recurring) { r.CategoryID = "home" }); old.ForHistoryOn(on(2, 10)).CategoryID != "transport" {
		t.Errorf("a bill that does not know when it was added keeps %+v", old.History)
	}
}

func TestEveryChangeOfASpreadBillEndsAVersion(t *testing.T) {
	for _, c := range []struct {
		name   string
		change func(*Recurring)
		first  time.Time // that money is put aside for afterwards
	}{
		{"price", func(r *Recurring) { r.Amount.Amount = -900_00 }, on(6, 20)},
		{"rhythm", func(r *Recurring) { r.Cadence = CadenceQuarterly }, on(6, 20)},
		{"due day", func(r *Recurring) { r.NextDue = on(8, 1) }, on(8, 1)},
		{"category", func(r *Recurring) { r.CategoryID = "food" }, on(6, 20)},
		{"account", func(r *Recurring) { r.AccountID = "other" }, on(6, 20)},
		{"paused", func(r *Recurring) { r.Paused = true }, time.Time{}},
		{"cancelled", func(r *Recurring) { r.CancelledOn = on(4, 10) }, time.Time{}},
		{"removed", func(r *Recurring) { r.RemovedOn = on(4, 10) }, time.Time{}},
		{"not spread any more", func(r *Recurring) { r.SmoothIntoBudgets = false }, time.Time{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			bill := insurance(t)
			after := changed(t, bill, on(4, 10), known{}, c.change)
			if len(after.History) != 1 || !after.History[0].Until.Equal(on(4, 9)) || after.History[0].Amount != bill.Amount || !after.FirstDue.Equal(c.first) {
				t.Fatalf("first due %v, history %+v", after.FirstDue, after.History)
			}
			if !after.EverSpread() || len(after.Versions()) != 2 || !after.Versions().On(on(4, 9)).Spread {
				t.Errorf("versions %+v", after.Versions())
			}
			if same := changed(t, after, on(5, 1), known{}, func(*Recurring) {}); len(same.History) != 1 || !same.FirstDue.Equal(c.first) {
				t.Errorf("a command that changes nothing leaves %+v", same.History)
			}
		})
	}
}

func TestAPaymentLeavesNoVersion(t *testing.T) {
	paid := changed(t, insurance(t), on(6, 20), known{paid: []time.Time{on(6, 20)}}, func(r *Recurring) { r.NextDue = on(6, 20).AddDate(1, 0, 0) })
	if paid.History != nil || !paid.FirstDue.Equal(on(6, 20)) {
		t.Errorf("first due %v, history %+v", paid.FirstDue, paid.History)
	}
	if owner, ok := paid.Versions().OwnerOf(on(6, 20)); !ok || owner != 0 {
		t.Errorf("June 20 counts to %d, %v", owner, ok)
	}
}

// What was put aside for a due day that nobody has to pay any more is let go of, and what was paid in advance is not.
func TestWhatAChangeLetsGoOf(t *testing.T) {
	due := on(6, 20)
	for _, c := range []struct {
		name    string
		today   time.Time
		known   known
		change  func(*Recurring)
		letGo   []time.Time
		through time.Time
	}{
		{"skipped", on(6, 1), known{skipped: []time.Time{due}}, func(r *Recurring) { r.NextDue = due.AddDate(1, 0, 0) }, nil, time.Time{}},
		{"skipped late", on(6, 25), known{skipped: []time.Time{due}}, func(r *Recurring) { r.NextDue = due.AddDate(1, 0, 0) }, []time.Time{due}, time.Time{}},
		{"paid in advance, then paused", on(6, 1), known{paid: []time.Time{due}}, func(r *Recurring) { r.NextDue, r.Paused = due.AddDate(1, 0, 0), true }, nil, due},
		{"late, then paused", on(7, 1), known{}, func(r *Recurring) { r.Paused = true }, nil, due},
		{"late, then removed", on(7, 1), known{}, func(r *Recurring) { r.RemovedOn = on(7, 1) }, []time.Time{due}, time.Time{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			after := changed(t, insurance(t), c.today, c.known, c.change)
			if len(after.History) != 1 {
				t.Fatalf("history %+v", after.History)
			}
			if v := after.History[0]; !slices.EqualFunc(v.LetGo, c.letGo, time.Time.Equal) || !v.Through.Equal(c.through) {
				t.Errorf("lets go of %v, counts until %v", v.LetGo, v.Through)
			}
		})
	}
	paused := changed(t, insurance(t), on(7, 1), known{}, func(r *Recurring) { r.Paused = true })
	removed := changed(t, paused, on(8, 1), known{}, func(r *Recurring) { r.RemovedOn = on(8, 1) })
	if _, owned := removed.Versions().OwnerOf(due); owned || len(removed.History) != 2 {
		t.Errorf("removed after it waited, June 20 still counts: %+v", removed.History)
	}
}

// A due day that was paid before money was put aside for such days was spent in full, and no version takes it back.
func TestADayPaidBeforeItWasSpread(t *testing.T) {
	bill := Recurring{ID: "bill", Amount: money.New(-300_00, "USD"), Cadence: CadenceQuarterly, NextDue: on(5, 15), CreatedAt: on(1, 2)}
	paid := known{paid: []time.Time{on(8, 15)}}
	after := changed(t, bill, on(4, 1), paid, func(r *Recurring) { r.SmoothIntoBudgets = true })
	if _, owned := after.Versions().OwnerOf(on(8, 15)); owned || !after.FirstDue.Equal(on(5, 15)) || !after.Versions().paidInFull(on(8, 15)) {
		t.Errorf("first due %v, history %+v", after.FirstDue, after.History)
	}
}

// A file from before there was a history says only when a bill stopped. It ran until then, and nobody noted what became of it.
func TestABillFromBeforeTheHistory(t *testing.T) {
	bill := Recurring{ID: "bill", Amount: money.New(-600_00, "USD"), Cadence: CadenceYearly, NextDue: on(6, 20), SmoothIntoBudgets: true, CancelledOn: on(4, 10),
		PastAmounts: []PastAmount{{Until: on(2, 20), Amount: money.New(-480_00, "USD")}, {Until: on(3, 1), Amount: money.Money{Amount: -500_00}}}}
	all := bill.Versions()
	if len(all) != 2 || !all[0].Unrecorded || !all[0].Steady || !all[0].Spread || !all[0].Until.Equal(on(4, 9)) || all[1].Spread {
		t.Fatalf("versions %+v", all)
	}
	for _, c := range []struct {
		day  time.Time
		want int64
	}{{on(2, 20), -480_00}, {on(2, 21), -500_00}, {on(3, 2), -600_00}, {on(5, 1), -600_00}} {
		if got := bill.AmountIn(all[0], c.day); got != money.New(c.want, "USD") {
			t.Errorf("on %s it asks for %v, want %d", c.day.Format("Jan 2"), got, c.want)
		}
	}
	bill.RemovedOn = on(3, 5)
	if all = bill.Versions(); !all[0].Until.Equal(on(3, 4)) {
		t.Errorf("removed before it was cancelled, it ran until %v", all[0].Until)
	}
	resumed := changed(t, bill, on(5, 1), known{}, func(r *Recurring) { r.CancelledOn, r.RemovedOn = time.Time{}, time.Time{} })
	if len(resumed.History) != 2 || !resumed.History[0].Unrecorded || !resumed.FirstDue.Equal(on(6, 20)) {
		t.Errorf("in use again: first due %v, history %+v", resumed.FirstDue, resumed.History)
	}
}

func TestAHistoryThatCannotBeRead(t *testing.T) {
	broken := errors.New("broken")
	bill := insurance(t)
	after := bill
	after.Amount.Amount = -1
	for name, from := range map[string]time.Time{"the due days until now": on(6, 20), "the next ones": on(4, 1)} {
		if _, err := after.KeepHistory(bill, from, func(time.Time) (Dealing, error) { return DueOpen, broken }); !errors.Is(err, broken) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A pause has the day on which somebody made it, for every bill, and so has the end of a pause or a cancellation.
func TestStops(t *testing.T) {
	bill := Recurring{ID: "bill", CategoryID: "home", AccountID: "chk", CreatedAt: on(1, 1), Cadence: CadenceMonthly, NextDue: on(3, 20)}
	pause, goOn := func(r *Recurring) { r.Paused = true }, func(r *Recurring) { r.Paused = false }
	paused := changed(t, bill, on(3, 10), known{}, pause)
	resumed := changed(t, paused, on(4, 15), known{}, goOn)
	cancelled := bill
	cancelled.CancelledOn = on(3, 10)
	both := cancelled
	both.RemovedOn = on(5, 1)
	old := bill // from before there was a history
	old.Paused = true
	oldCancelled := old
	oldCancelled.CancelledOn = on(5, 1)
	for _, tt := range []struct {
		name string
		bill Recurring
		want []Stop
	}{
		{"it goes on", bill, nil},
		{"paused", paused, []Stop{{From: on(3, 10)}}},
		{"paused, and goes on", resumed, []Stop{{on(3, 10), on(4, 15)}}},
		{"paused twice", changed(t, resumed, on(5, 2), known{}, pause), []Stop{{on(3, 10), on(4, 15)}, {From: on(5, 2)}}},
		{"another category during the pause", changed(t, paused, on(3, 20), known{}, func(r *Recurring) { r.CategoryID = "food" }), []Stop{{From: on(3, 10)}}},
		{"paused and taken back on the same day", changed(t, paused, on(3, 10), known{}, goOn), nil},
		{"paused on the day it was added", changed(t, bill, on(1, 1), known{}, pause), []Stop{{From: on(1, 1)}}},
		{"cancelled", cancelled, []Stop{{From: on(3, 10)}}},
		{"cancelled, then removed", both, []Stop{{From: on(3, 10)}}},
		{"cancelled, and taken back", changed(t, cancelled, on(4, 15), known{}, func(r *Recurring) { r.CancelledOn = time.Time{} }), []Stop{{on(3, 10), on(4, 15)}}},
		{"paused, then cancelled", changed(t, paused, on(4, 15), known{}, func(r *Recurring) { r.CancelledOn = on(4, 15) }), []Stop{{From: on(3, 10)}}},
		{"nobody knows since when", old, nil},
		{"nobody knows since when, and it goes on", changed(t, old, on(4, 15), known{}, goOn), nil},
		{"nobody knows since when, then cancelled", oldCancelled, []Stop{{From: on(5, 1)}}},
		{"a spread bill", changed(t, insurance(t), on(4, 10), known{}, pause), []Stop{{From: on(4, 10)}}},
	} {
		if got := tt.bill.Stops(); !slices.Equal(got, tt.want) {
			t.Errorf("%s: %v, want %v", tt.name, got, tt.want)
		}
	}
}
