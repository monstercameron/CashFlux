// SPDX-License-Identifier: MIT

package kernelread_test

import (
	"maps"
	"testing"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/repay"
)

func TestWasAdded(t *testing.T) {
	f := seeded(t)
	change := func(plan func(tx *kernel.Tx) error) kernel.Receipt {
		t.Helper()
		receipt, err := f.Do(t.Context(), kernel.Command{Name: "test.change", Needs: kernel.EditRecords, Plan: plan})
		if err != nil {
			t.Fatal(err)
		}
		return receipt
	}
	trip := func(id, name string) domain.Event {
		return domain.Event{ID: id, Name: name, Start: day(1), CreatedAt: kerneltest.Now}
	}
	change(func(tx *kernel.Tx) error { return kernel.Create(tx, kernel.Events, trip("stays", "Stays")) })
	gone := change(func(tx *kernel.Tx) error { return kernel.Create(tx, kernel.Events, trip("gone", "Gone")) })
	if _, err := f.Kernel.Undo(t.Context(), gone); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, f, kernel.Events, trip("older", "Older")) // written past the kernel, so the history does not know it
	change(func(tx *kernel.Tx) error { return kernel.Put(tx, kernel.Events, trip("older", "Changed")) })

	ask := func(table string, ids ...string) map[string]bool {
		t.Helper()
		return read(t, f, func(r kernel.Reader) (map[string]bool, error) { return kernelread.WasAdded(r, table, ids...) })
	}
	if got := ask("events", "stays", "gone", "older", "never"); !maps.Equal(got, map[string]bool{"stays": true, "gone": true}) {
		t.Errorf("got %v", got)
	}
	if got := ask("tasks", "gone"); len(got) != 0 {
		t.Errorf("another kind of record with that id: %v", got)
	}
	if got := ask("events"); len(got) != 0 {
		t.Errorf("without ids: %v", got)
	}

	// A named value counts too: bookings leave one for each due date.
	booked := bills.BookedKey("gym", day(5))
	receipt := change(func(tx *kernel.Tx) error { return kernel.SetValue(tx, kernel.Values, booked, "1") })
	if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	got := read(t, f, func(r kernel.Reader) (map[string]bool, error) {
		return kernelread.WasSet(r, booked, bills.BookedKey("gym", day(6)))
	})
	if !maps.Equal(got, map[string]bool{booked: true}) {
		t.Errorf("named values: %v", got)
	}

	f.Unreadable("a damaged history is not an empty one")
	f.Store.Write(t, kernel.History.Table(), "damaged", "no record")
	if _, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (map[string]bool, error) { return kernelread.WasAdded(r, "events", "gone") }); err == nil {
		t.Error("a history that cannot be read is not an error")
	}
}

// Whoever judges a payment day hears which bookings somebody undid, and only those.
func TestPayableKnowsWhatWasTakenBack(t *testing.T) {
	f := seeded(t)
	receipt, err := f.Do(t.Context(), kernel.Command{Name: "test.book", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.SetValue(tx, kernel.Values, bills.BookedKey("gym", day(5)), "1")
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	household := read(t, f, func(r kernel.Reader) (repay.Household, error) { return kernelread.Payable(r, f.Now()) })
	for id, days := range map[string]map[int]bool{"gym": {5: true, 6: false}, "rent": {5: false}} {
		for d, want := range days {
			if got, err := household.TakenBack(id, day(d)); err != nil || got != want {
				t.Errorf("%s on day %d: %v, %v", id, d, got, err)
			}
		}
	}
}
