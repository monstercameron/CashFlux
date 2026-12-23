// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"bytes"
	"maps"
	"strings"
	"syscall/js"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/keep/browserdisk"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/saved"
	"github.com/monstercameron/CashFlux/internal/store"
)

// wholeOnly is a place that takes only whole households, as it does by itself when there are many changes.
type wholeOnly struct{ device.Drawer }

// failPuts asks fails about each record that is written, by its name, and makes the ones fail for which it
// returns true. The failure comes at that record and not before it, so what was written until then has to be
// taken back.
func failPuts(t *testing.T, fails func(name string) bool) {
	t.Helper()
	prototype := objectStores(t)
	original := prototype.Get("put")
	failure := js.Global().Get("Function").New(`var err = new Error("refused in a test"); err.name = "QuotaExceededError"; throw err;`)
	hook := js.FuncOf(func(this js.Value, args []js.Value) any {
		if len(args) > 1 && fails(args[1].String()) {
			return this.Get("_tx").Call("_enqueue", true, failure)
		}
		return original.Call("call", this, args[0], args[1])
	})
	prototype.Set("put", hook)
	t.Cleanup(func() {
		prototype.Set("put", original)
		hook.Release()
	})
}

// unsavedReplacement is a window of the new app that has put another household in the place of the saved
// one and has not saved it yet. As changes it lies beside the old one, and otherwise it is written whole.
func unsavedReplacement(t *testing.T, changes bool) (*appstate.App, *keep.Keeper) {
	t.Helper()
	a := jrnlApp(t)
	place := keep.NewPlace(browserdisk.Disk{}, nil)
	var drawer device.Drawer = place
	if !changes {
		drawer = wholeOnly{place}
	}
	// Without a clock nothing is tried again before the test has looked.
	keeper := keep.New(place, keep.Options{After: func(time.Duration, func()) func() { return func() {} }})
	if found, err := keeper.Open(t.Context(), device.New(a, device.Options{Drawer: drawer})); err != nil || !found {
		t.Fatalf("Open = %v, %v", found, err)
	}
	other := store.SampleDataset()
	other.Transactions = other.Transactions[2:5]
	if err := a.Store().Load(other); err != nil {
		t.Fatal(err)
	}
	return a, keeper
}

// assertReplaced says that this app reads exactly the household of a, and that it was written as intended.
func assertReplaced(t *testing.T, a *appstate.App, before durableDatasetSnapshot, changes bool) {
	t.Helper()
	after := jrnlRead(t)
	if beside := after.Values[datasetStoreKey] == before.Values[datasetStoreKey]; beside != changes {
		t.Errorf("written beside the old household: %v, want %v", beside, changes)
	}
	raw, repair, err := recoverDatasetSnapshot(after)
	if err != nil || repair {
		t.Fatalf("this app reads the new household: repair %v, %v", repair, err)
	}
	ds, err := store.Import([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	want, err := a.Store().Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.Export(ds)
	if err != nil {
		t.Fatal(err)
	}
	if wanted, err := store.Export(want); err != nil || !bytes.Equal(got, wanted) {
		t.Errorf("it is another household: %d transactions, want %d, %v", len(ds.Transactions), len(want.Transactions), err)
	}
}

// The new app puts another household in the place of the saved one, and the browser refuses one of the
// records in the middle of it. Whichever that is, the saved household stays whole, a window that opens
// then finds it, and the next save works (#695).
func TestTheNewAppStoresAReplacementWholeOrNotAtAll(t *testing.T) {
	named := func(key string) func(string) bool { return func(name string) bool { return name == key } }
	record := func(end string) func(string) bool {
		return func(name string) bool {
			return strings.HasPrefix(name, recordWorkspacePrefix(jrnlFixtureWorkspace)) && strings.HasSuffix(name, end)
		}
	}
	for _, c := range []struct {
		name    string
		changes bool
		refused func(name string) bool
	}{
		{"whole, the household", false, named(datasetStoreKey)},
		{"whole, its head", false, named(datasetHeadKey)},
		{"whole, its generation", false, named(datasetGenKey)},
		{"whole, its backup", false, named(datasetCheckpointBackupKey)},
		{"changes, the first", true, record(":0")},
		{"changes, their list", true, record(":batch")},
		{"changes, the head", true, named(datasetHeadKey)},
		{"changes, the generation", true, named(datasetGenKey)},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := jrnlFixture(t)
			a, keeper := unsavedReplacement(t, c.changes)
			before := jrnlRead(t)
			failed := false
			failPuts(t, func(name string) bool {
				if failed || !c.refused(name) {
					return false
				}
				failed = true
				return true
			})
			if err := keeper.Save(t.Context()); err == nil || !failed {
				t.Fatalf("Save = %v, and the write failed: %v", err, failed)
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
			assertReplaced(t, a, before, c.changes)
		})
	}
}

// As above, for many of the records that a replacement as changes consists of, wherever they come in the
// transaction. All 226 take more than five minutes; each of them was refused once when this was written.
func TestTheNewAppStoresNoPartOfTheChanges(t *testing.T) {
	const step = 15
	jrnlFixture(t)
	a, keeper := unsavedReplacement(t, true)
	before := jrnlRead(t)
	puts, refused := 0, 0
	failPuts(t, func(name string) bool {
		if !strings.HasPrefix(name, saved.DatasetKey) {
			return false
		}
		puts++
		return puts-1 == refused
	})
	for ; ; refused += step {
		puts = 0
		err := keeper.Save(t.Context())
		if err == nil {
			break
		}
		if puts <= refused {
			t.Fatalf("nothing was refused, and it is not saved: %v", err)
		}
		if after := jrnlRead(t); !maps.Equal(after.Values, before.Values) {
			t.Fatalf("a part of it was saved when record %d was refused", refused)
		}
	}
	// Besides the changes there are their list, the head and the generation.
	if written := len(jrnlRead(t).Values) - len(before.Values); refused < puts || puts < written || written < 10*step {
		t.Errorf("it ended at record %d of %d, and %d are new", refused, puts, written)
	}
	assertReplaced(t, a, before, true)
}
