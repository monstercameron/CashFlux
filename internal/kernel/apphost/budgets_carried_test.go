// SPDX-License-Identifier: MIT

package apphost

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine"
)

// One device lets what is left in a budget go, and the other one renames another budget. Joined in any way, and from a backup, the
// finished months have what they had on both.
func TestWhatABudgetCarriedReachesTheOtherDevice(t *testing.T) {
	ds, err := store.Import(budgetHousehold(t, "a", "b"))
	if err != nil {
		t.Fatal(err)
	}
	day := newDevice(t, budgetHousehold(t, "a")).host.Kernel.Now()
	month := time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, time.UTC)
	ds.Budgets[0].Rollover, ds.Budgets[0].RolloverStart = true, month.AddDate(0, -3, 0)
	raw, err := store.Export(ds)
	if err != nil {
		t.Fatal(err)
	}
	limits := func(d *syncedDevice) (out []int64) {
		for back := -4; back <= 1; back++ {
			why, err := d.host.Budgets.Why(t.Context(), "a", month.AddDate(0, back, 0))
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, why.Line.Limit.Amount)
		}
		return out
	}
	here, there := newDevice(t, raw), newDevice(t, raw)
	if got, want := limits(here), []int64{100_00, 100_00, 200_00, 300_00, 400_00, 500_00}; !reflect.DeepEqual(got, want) {
		t.Fatalf("the months have %v, want %v", got, want)
	}
	form, err := here.host.Budgets.Form(t.Context(), "a", day)
	if err != nil {
		t.Fatal(err)
	}
	form.Draft.CarryOver = false
	stopped, err := here.host.Budgets.Edit(t.Context(), budgets.Edit{Draft: form.Draft, Stamp: form.Stamp})
	if err != nil {
		t.Fatal(err)
	}
	renamed := renameBudget(t, there, "b", "Another name")
	mine, theirs := recordChangesOf(here, stopped), recordChangesOf(there, renamed)
	if rec := syncengine.ReconcileBatches(mine, false, []syncengine.ChangeBatch{{Kind: syncengine.BatchKindRecords, Changes: theirs}}); rec.HasConflict {
		t.Fatalf("two budgets are in conflict: %+v", rec)
	}
	want := []int64{100_00, 100_00, 200_00, 300_00, 100_00, 100_00}
	for _, prefer := range []syncengine.MergePreference{syncengine.PreferLocal, syncengine.PreferServer} {
		for name, pending := range map[string][]store.RecordChange{"by change": mine, "as wholes": nil} {
			merged, _, err := syncengine.MergeDatasets(deviceFile(t, here), deviceFile(t, there), pending, nil, prefer)
			if err != nil {
				t.Fatal(err)
			}
			if got := limits(newDevice(t, merged)); (pending != nil || prefer == syncengine.PreferLocal) && !reflect.DeepEqual(got, want) {
				t.Errorf("%s, %s: the months have %v, want %v", prefer, name, got, want)
			}
		}
	}
	back := newDevice(t, deviceFile(t, here))
	if got := limits(back); !reflect.DeepEqual(got, want) {
		t.Errorf("from the backup the months have %v, want %v", got, want)
	}
	if _, err := back.host.Kernel.Undo(t.Context(), stopped); err != nil {
		t.Fatal(err)
	}
	was, err := kernel.Query(t.Context(), back.host.Kernel, func(r kernel.Reader) (domain.Budget, error) { return kernel.Require(r, kernel.Budgets, "a") })
	if err != nil || !was.Rollover || len(was.CarriedUntil) > 0 || !was.RolloverStart.Equal(ds.Budgets[0].RolloverStart) {
		t.Errorf("after Undo it is %+v (%v)", was, err)
	}
}
