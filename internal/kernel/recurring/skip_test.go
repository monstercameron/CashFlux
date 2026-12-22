// SPDX-License-Identifier: MIT

package recurring

import (
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// A skipped due date is not asked about, is in no forecast and is not booked, and the next one comes as
// always.
func TestSkipLeavesOneDueDateOut(t *testing.T) {
	auto := bill("gym", day(3, 15))
	auto.Autopost = true
	f, api := setup(t, auto)
	receipt, err := api.Skip(t.Context(), "gym", day(3, 15))
	if err != nil {
		t.Fatal(err)
	}
	if posted, err := api.PostDue(t.Context()); err != nil || posted.Count != 0 || len(booked(t, f)) != 0 {
		t.Errorf("the app books it all the same: %+v, %v", posted, err)
	}
	dates := func() map[time.Time]DueState {
		out := map[time.Time]DueState{}
		page, err := api.Page(t.Context(), View{From: day(3, 1), To: day(4, 30)})
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range page.Agenda.Dues {
			out[d.Day] = d.State
		}
		return out
	}
	if got := dates(); len(got) != 2 || got[day(3, 15)] != Skipped || got[day(4, 15)] != Open {
		t.Errorf("after skipping: %v", got)
	}
	detail, err := api.Item(t.Context(), "gym")
	if err != nil || detail.Bill == nil || !detail.Bill.Day.Equal(day(4, 15)) || len(detail.Past) != 1 || detail.Past[0].State != Skipped || detail.Lowest != nil {
		t.Errorf("the item: %+v, %v", detail, err)
	}
	for _, due := range []time.Time{day(3, 15), day(4, 16), day(2, 15)} {
		_, err := api.Skip(t.Context(), "gym", due)
		refused(t, err, ProblemNotDue)
	}
	if _, err := api.Skip(t.Context(), "gone", day(3, 15)); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("an item that is gone: %v", err)
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	if posted, err := api.PostDue(t.Context()); err != nil || posted.Count != 1 {
		t.Errorf("after undo: %+v, %v", posted, err)
	}
}

// Marking as paid can be undone too after the app has looked for something to book.
func TestUndoingAMarkOpensTheDueDate(t *testing.T) {
	auto := bill("gym", day(3, 15))
	auto.Autopost = true
	f, api := setup(t, auto)
	receipt, err := api.MarkPaid(t.Context(), "recurring:gym", day(3, 15))
	if err != nil {
		t.Fatal(err)
	}
	if posted, err := api.PostDue(t.Context()); err != nil || posted.Changed() {
		t.Errorf("there was nothing to do: %+v, %v", posted, err)
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	if posted, err := api.PostDue(t.Context()); err != nil || posted.Count != 1 || !booked(t, f)[0].Date.Equal(day(3, 15)) {
		t.Errorf("after undo: %+v, %v", posted, err)
	}
}

func TestMoveAndSkipRefuse(t *testing.T) {
	f, api := setup(t, bill("gym", day(3, 25)))
	if _, err := api.Move(t.Context(), "gone", day(3, 25), day(3, 26)); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("moving an item that is gone: %v", err)
	}
	f.Store.Write(t, "appkv", bills.PaidKey, "{")
	if _, err := api.Move(t.Context(), "gym", day(3, 25), day(3, 26)); err == nil {
		t.Error("moved without knowing what is paid")
	}
	if _, err := api.Skip(t.Context(), "gym", day(3, 25)); err == nil {
		t.Error("skipped without knowing what is paid")
	}
	f.Store.Write(t, "appkv", bills.PaidKey, "{}") // The books are checked at the end.
}
