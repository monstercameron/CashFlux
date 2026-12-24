// SPDX-License-Identifier: MIT

package activity_test

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func inEvent(id, eventID, payment string) domain.TxnLink {
	return domain.TxnLink{ID: id, Kind: domain.TxnLinkEventTxn, TxnIDs: []string{payment}, EventID: eventID}
}

// relink is a command that takes links away and writes others.
func relink(f fixture, name string, away []string, links ...domain.TxnLink) string {
	return f.do(kernel.Command{Name: name, Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		for _, id := range away {
			if _, err := kernel.Delete(tx, kernel.TxnLinks, id); err != nil {
				return err
			}
		}
		for _, link := range links {
			if err := kernel.Put(tx, kernel.TxnLinks, link); err != nil {
				return err
			}
		}
		return nil
	}})
}

// shower is a household with two events and three payments. Nothing of it is in the history.
func shower(t *testing.T) fixture {
	f := newFixture(t)
	kerneltest.Seed(t, f.Fixture, kernel.Transactions, shopping("crib", "Babylist", -30000), shopping("paint", "Hardware store", -4000), shopping("cake", "Bakery", -2500))
	kerneltest.Seed(t, f.Fixture, kernel.Events, domain.Event{ID: "nursery", Name: "Nursery", Start: on(2)}, domain.Event{ID: "party", Name: "Party", Start: on(20)})
	return f
}

type told struct {
	kind    activity.Kind
	action  activity.Action
	name    string
	records int
	fields  []activity.Field
}

func tell(c activity.Change) told { return told{c.Kind, c.Action, c.Name, c.Records, c.Fields} }

func (a told) equal(b told) bool {
	return a.kind == b.kind && a.action == b.action && a.name == b.name && a.records == b.records && slices.Equal(a.fields, b.fields)
}

func event(now, before any) []activity.Field {
	return []activity.Field{{Key: activity.FieldEvent, Now: now, Before: before}}
}

// Putting a payment into an event is a change to the payment, and says which event it was.
func TestAPaymentOfAnEvent(t *testing.T) {
	f := shower(t)
	added := relink(f, "events.tag", nil, inEvent("l1", "nursery", "crib"))
	moved := relink(f, "transactions.edit", []string{"l1"}, inEvent("l2", "party", "crib"))
	several := relink(f, "events.choose", nil, inEvent("l3", "party", "paint"), inEvent("l4", "party", "cake"))
	// Taking it out can leave a note that it is no part of the event, which this version may not know.
	taken := relink(f, "events.untag", []string{"l2"}, domain.TxnLink{ID: "l5", Kind: "event-left-out", TxnIDs: []string{"crib"}, EventID: "party"})
	declined := relink(f, "events.choose", nil, domain.TxnLink{ID: "l6", Kind: "event-left-out", TxnIDs: []string{"crib"}, EventID: "nursery"})
	want := map[string]told{
		added:    {activity.Transaction, activity.Changed, "Babylist", 1, event("Nursery", nil)},
		moved:    {activity.Transaction, activity.Changed, "Babylist", 1, event("Party", "Nursery")},
		several:  {activity.Transaction, activity.Changed, "Hardware store", 2, event("Party", nil)},
		taken:    {activity.Transaction, activity.Changed, "Babylist", 1, event(nil, "Party")},
		declined: {activity.Transaction, activity.Changed, "Babylist", 1, nil},
	}
	check := func(when string) {
		t.Helper()
		for id, want := range want {
			if got := tell(f.change(id).Change); !got.equal(want) {
				t.Errorf("%s: got %+v, want %+v", when, got, want)
			}
		}
	}
	check("at first")

	details := f.change(several)
	if details.Open != (activity.Ref{Kind: activity.Transaction, ID: "paint"}) || len(details.Records) != 1 {
		t.Fatalf("got %+v", details)
	}
	if other := details.Records[0]; other.ID != "cake" || other.Name != "Bakery" || other.Kind != activity.Transaction || other.Action != activity.Changed || !slices.Equal(other.Fields, event("Party", nil)) {
		t.Errorf("the other payment is %+v", other)
	}
	var later []string
	for _, change := range f.change(added).Later {
		later = append(later, change.ID)
	}
	if want := []string{declined, taken, moved}; !slices.Equal(later, want) {
		t.Errorf("later changes to the payment: %v, want %v", later, want)
	}
	for name, tt := range map[string]struct {
		view activity.View
		want []string
	}{
		"the payment": {activity.View{Record: activity.Ref{Kind: activity.Transaction, ID: "cake"}}, []string{several}},
		"its name":    {activity.View{Search: "bakery"}, []string{several}},
		"its group":   {activity.View{Group: activity.Transactions}, []string{declined, taken, several, moved, added}},
		"no other":    {activity.View{Group: activity.AnythingElse}, nil},
	} {
		if got := ids(f.page(tt.view)); !slices.Equal(got, tt.want) {
			t.Errorf("%s: got %v, want %v", name, got, tt.want)
		}
	}

	// The names stay when the records go.
	remove(f, "transactions.remove", kernel.Transactions, "crib")
	remove(f, "events.remove", kernel.Events, "party")
	check("when they are gone")
	if open := f.change(added).Open; open != (activity.Ref{}) {
		t.Errorf("a payment that is gone opens as %+v", open)
	}
}

// An undo says what becomes of the payment, and is about it too.
func TestUndoingAPaymentOfAnEvent(t *testing.T) {
	f := shower(t)
	added := relink(f, "events.tag", nil, inEvent("l1", "nursery", "crib"))
	if plan := f.plan(added); plan.Effect != activity.Changed || !slices.Equal(plan.Fields, event("Nursery", nil)) {
		t.Errorf("got %s, %+v", plan.Effect, plan.Fields)
	}
	undone := f.undo(added)
	if got, want := tell(f.change(undone).Change), (told{activity.Transaction, activity.Undid, "Babylist", 1, nil}); !got.equal(want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if plan := f.plan(added); !plan.PutsBack || plan.Effect != activity.Changed || !slices.Equal(plan.Fields, event(nil, "Nursery")) {
		t.Errorf("putting back: %s, %+v", plan.Effect, plan.Fields)
	}
}

// A link that a command wrote beside the payment itself is no record of its own, and what it wrote
// for another one, or for an event, comes after that.
func TestALinkBesideOtherRecords(t *testing.T) {
	f := shower(t)
	gift := shopping("gift", "Toy shop", -1500)
	booked := f.do(kernel.Command{Name: "transactions.add", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		refund := domain.TxnLink{ID: "l2", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"cake", "gift"}}
		for _, link := range []domain.TxnLink{inEvent("l1", "party", "gift"), refund} {
			if err := kernel.Put(tx, kernel.TxnLinks, link); err != nil {
				return err
			}
		}
		return kernel.Put(tx, kernel.Transactions, gift)
	}})
	got := f.change(booked)
	if got.Change.Name != "Toy shop" || got.Change.Action != activity.Added || got.Change.Records != 1 || got.Fields[len(got.Fields)-1] != event("Party", nil)[0] {
		t.Errorf("got %+v, %+v", got.Change, got.Fields)
	}
	if len(got.Records) != 1 || got.Records[0].Name != "Bakery" || got.Records[0].Action != activity.Changed || len(got.Records[0].Fields) != 0 {
		t.Errorf("beside it: %+v", got.Records)
	}

	over := f.do(kernel.Command{Name: "events.remove", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if _, err := kernel.Delete(tx, kernel.TxnLinks, "l1"); err != nil {
			return err
		}
		_, err := kernel.Delete(tx, kernel.Events, "party")
		return err
	}})
	got = f.change(over)
	if want := (told{activity.Event, activity.Removed, "Party", 1, got.Change.Fields}); !tell(got.Change).equal(want) {
		t.Errorf("got %+v, want %+v", got.Change, want)
	}
	if len(got.Records) != 1 || got.Records[0].Name != "Toy shop" || !slices.Equal(got.Records[0].Fields, event(nil, "Party")) {
		t.Errorf("beside it: %+v", got.Records)
	}
}

// When the values are no longer kept, nobody can say which payment and which event it was.
func TestAPaymentOfAnEventThatIsForgotten(t *testing.T) {
	f := shower(t)
	relink(f, "events.tag", nil, inEvent("l1", "party", "crib"))
	taken := relink(f, "events.untag", []string{"l1"})
	f.Clock.Set(f.Now().AddDate(0, 6, 0))
	if _, err := f.TrimHistory(t.Context()); err != nil {
		t.Fatal(err)
	}
	got := f.change(taken)
	if want := (told{activity.Transaction, activity.Changed, "", 1, nil}); !tell(got.Change).equal(want) || got.Open != (activity.Ref{}) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
