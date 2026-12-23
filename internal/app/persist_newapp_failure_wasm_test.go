// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"maps"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/keep/browserdisk"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/store"
)

// The new app puts another household in the place of the saved one, and the browser refuses one of the
// records in the middle of it. Whichever that is, the saved household stays whole, a window that opens
// then finds it, and the next save works (#695).
func TestTheNewAppStoresAReplacementWholeOrNotAtAll(t *testing.T) {
	wholeOrNotAtAll(t, browserdisk.Disk{})
}

func wholeOrNotAtAll(t *testing.T, disk keep.Disk) {
	t.Helper()
	for _, key := range []string{datasetStoreKey, datasetHeadKey, datasetGenKey, datasetCheckpointBackupKey} {
		t.Run(key, func(t *testing.T) {
			f := jrnlFixture(t)
			a := jrnlApp(t)
			place := keep.NewPlace(disk, nil)
			// Without a clock nothing is tried again before the test has looked.
			keeper := keep.New(place, keep.Options{After: func(time.Duration, func()) func() { return func() {} }})
			if found, err := keeper.Open(t.Context(), device.New(a, device.Options{Drawer: place})); err != nil || !found {
				t.Fatalf("Open = %v, %v", found, err)
			}
			before := jrnlRead(t)
			other := store.SampleDataset()
			other.Transactions = other.Transactions[2:5]
			if err := a.Store().Load(other); err != nil {
				t.Fatal(err)
			}

			failed := solp23FailPut(t, key)
			if err := keeper.Save(t.Context()); err == nil || !*failed {
				t.Fatalf("Save = %v, and the write failed: %v", err, *failed)
			}
			if after := jrnlRead(t); !maps.Equal(after.Values, before.Values) {
				t.Error("a part of it was saved")
			}
			if got := keeper.Status(); got.State != settings.SavingFails || got.Trouble != settings.TroubleNoRoom {
				t.Errorf("the person is told %+v", got)
			}
			next, _ := newAppWindow(t)
			jrnlAssertRow(t, next, f.row.ID, f.row.Desc)

			if err := keeper.Save(t.Context()); err != nil {
				t.Fatalf("nothing is saved any more: %v", err)
			}
			raw, repair, err := recoverDatasetSnapshot(jrnlRead(t))
			if err != nil || repair {
				t.Fatalf("this app reads the new household: repair %v, %v", repair, err)
			}
			if ds, err := store.Import([]byte(raw)); err != nil || len(ds.Transactions) != len(other.Transactions) {
				t.Errorf("%d transactions, want %d, %v", len(ds.Transactions), len(other.Transactions), err)
			}
		})
	}
}
