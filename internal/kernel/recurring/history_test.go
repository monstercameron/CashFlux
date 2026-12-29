// SPDX-License-Identifier: MIT

package recurring

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// spreadCarBill is due every three months, on March 17 for the first time, and money is put aside for it.
func spreadCarBill() domain.Recurring {
	return carBill(func(b *domain.Recurring) {
		b.Cadence, b.PaysAccountID, b.CategoryID, b.SmoothIntoBudgets = domain.CadenceQuarterly, "car", "fun", true
		b.CreatedAt, b.FirstDue = day(1, 2), day(3, 17)
	})
}

// What was put aside for a due day stays with it when it was paid, also in advance, and is let go of when a bill is removed that
// nobody paid.
func TestWhatBecomesOfADueDay(t *testing.T) {
	due := day(3, 17)
	for name, c := range map[string]struct {
		paid, today, through time.Time
		letGo                []time.Time
	}{
		"paid":            {due, day(3, 20), due, nil},
		"paid in advance": {day(3, 2), day(3, 4), due, nil},
		"nobody paid":     {time.Time{}, day(3, 20), time.Time{}, []time.Time{due}},
		"not yet due":     {time.Time{}, day(3, 2), time.Time{}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := setup(t, spreadCarBill())
			if !c.paid.IsZero() {
				f.Clock.Set(c.paid.Add(12 * time.Hour))
				if _, err := api.Pay(t.Context(), Payment{ID: "car-bill", Due: due}); err != nil {
					t.Fatal(err)
				}
			}
			f.Clock.Set(c.today.Add(12 * time.Hour))
			if _, err := api.Remove(t.Context(), "car-bill"); err != nil {
				t.Fatal(err)
			}
			got := item(t, f, "car-bill")
			if len(got.History) != 1 {
				t.Fatalf("history %+v", got.History)
			}
			if v := got.History[0]; !v.Through.Equal(c.through) || !slices.EqualFunc(v.LetGo, c.letGo, time.Time.Equal) {
				t.Errorf("counts until %v, lets go of %v; want %v and %v", v.Through, v.LetGo, c.through, c.letGo)
			}
		})
	}
}

// A due day that is skipped after it came lets go of its money, although nothing about the bill itself changes.
func TestSkippingLetsGo(t *testing.T) {
	bill := bill("gym", day(3, 10))
	bill.Cadence, bill.SmoothIntoBudgets, bill.FirstDue, bill.CreatedAt = domain.CadenceYearly, true, day(3, 10), day(1, 2)
	f, api := setup(t, bill)
	f.Clock.Set(day(3, 20).Add(12 * time.Hour))
	before := f.Store.Dump()
	skipped, err := api.Skip(t.Context(), "gym", day(3, 10))
	if err != nil {
		t.Fatal(err)
	}
	if got := item(t, f, "gym"); len(got.History) != 1 || !slices.EqualFunc(got.History[0].LetGo, []time.Time{day(3, 10)}, time.Time.Equal) {
		t.Errorf("history %+v", got.History)
	}
	if _, err := f.Undo(t.Context(), skipped); err != nil {
		t.Fatal(err)
	}
	if after := f.Store.Dump(); !reflect.DeepEqual(before, after) {
		t.Error("Undo leaves something behind")
	}
}

// A change is refused as a whole when one of its reads fails: no bill gets half a history.
func TestAChangeWhoseReadsFail(t *testing.T) {
	for name, do := range map[string]func(API) error{
		"remove": func(api API) error { _, err := api.Remove(t.Context(), "car-bill"); return err },
		"pause":  func(api API) error { _, err := api.Pause(t.Context(), "car-bill", true); return err },
		"cancel": func(api API) error { _, err := api.Cancel(t.Context(), "Car payment"); return err },
		"skip":   func(api API) error { _, err := api.Skip(t.Context(), "car-bill", day(3, 17)); return err },
		"price": func(api API) error {
			_, err := api.AcceptPrice(t.Context(), PriceChange{ID: "car-bill", Price: usd(500_00)})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			f, _ := setup(t, spreadCarBill())
			f.Clock.Set(day(3, 20).Add(12 * time.Hour))
			before := f.Store.Dump()
			for works := 0; ; works++ {
				d := &disk{Storage: f.Store, left: works}
				k, err := kernel.New(kernel.Config{Storage: d, Clock: f.Clock, Identity: f.Identity, Reactions: Reactions(), Invariants: Invariants()})
				if err != nil {
					t.Fatal(err)
				}
				err = do(New(k))
				if !d.failed {
					if err != nil {
						t.Fatal(err)
					}
					break
				}
				if !errors.Is(err, errDisk) || !reflect.DeepEqual(before, f.Store.Dump()) {
					t.Fatalf("read %d fails: %v", works, err)
				}
			}
			if got := item(t, f, "car-bill"); len(got.History) != 1 {
				t.Errorf("history %+v", got.History)
			}
		})
	}
}
