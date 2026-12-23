// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"errors"
	"maps"
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/keep/browserdisk"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/store"
)

// newAppWindow is the new app's window on the same storage.
func newAppWindow(t *testing.T) (*appstate.App, *keep.Keeper) {
	t.Helper()
	a := jrnlApp(t)
	place := keep.NewPlace(browserdisk.Disk{}, nil)
	keeper := keep.New(place, keep.Options{})
	home := device.New(a, device.Options{Drawer: place, Observers: []kernel.Observer{keeper}})
	if found, err := keeper.Open(t.Context(), home); err != nil || !found {
		t.Fatalf("the new app finds a household: %v, %v", found, err)
	}
	return a, keeper
}

// What one app has saved, with its journal, opens in the other and back again (#695).
func TestTheNewAppAndThisOneShareAHousehold(t *testing.T) {
	f := jrnlFixture(t)
	before := jrnlRead(t)
	if before.Values[datasetHeadKey] == "" {
		t.Fatal("the fixture has no journal")
	}
	a, keeper := newAppWindow(t)
	jrnlAssertRow(t, a, f.row.ID, f.row.Desc)
	want, err := f.app.Store().Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	got, err := a.Store().Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Accounts) != len(want.Accounts) || len(got.Categories) != len(want.Categories) || len(got.Members) != len(want.Members) || len(got.Transactions) != len(want.Transactions) {
		t.Errorf("records are missing")
	}

	changed := f.row
	changed.Desc = "Changed in the new app"
	if err := a.PutTransaction(changed); err != nil {
		t.Fatal(err)
	}
	if err := keeper.Save(t.Context()); err != nil {
		t.Fatal(err)
	}
	after := jrnlRead(t)
	raw, repair, err := recoverDatasetSnapshot(after)
	if err != nil || repair {
		t.Fatalf("this app reads what the new one saved: repair %v, %v", repair, err)
	}
	ds := solp22AssertRow(t, raw, changed)
	if len(ds.Transactions) != len(want.Transactions) {
		t.Errorf("%d transactions, want %d", len(ds.Transactions), len(want.Transactions))
	}
	if after.Values[datasetOwnerKey] != before.Values[datasetOwnerKey] || after.Values[datasetGenKey] == before.Values[datasetGenKey] {
		t.Error("another owner, or a save that a window of this app does not notice")
	}
	if _, again := newAppWindow(t); again.Status().State != settings.SavingQuiet {
		t.Errorf("Status = %+v", again.Status())
	}

	// A window of this app saves. The new one has a change of its own and does not write over it.
	solp22Batch(t, map[string]string{datasetStoreKey: before.Values[datasetStoreKey], datasetHeadKey: "", datasetGenKey: before.Values[datasetGenKey]}, nil)
	changed.Desc = "Too late"
	if err := a.PutTransaction(changed); err != nil {
		t.Fatal(err)
	}
	if err := keeper.Save(t.Context()); !errors.Is(err, keep.ErrUnsaved) || keeper.Status().State != settings.SavingStopped {
		t.Fatalf("Save = %v, Status = %+v", err, keeper.Status())
	}
	if now := jrnlRead(t); now.Values[datasetStoreKey] != before.Values[datasetStoreKey] {
		t.Fatal("the new app wrote over the other window")
	}
}

// This app adds only a change to its journal and leaves the checkpoint as it is. A window of the new app
// notices: with a change of its own it stops, and without one it follows.
func TestTheNewAppNoticesAJournalThatGrew(t *testing.T) {
	f := jrnlFixture(t)
	busy, stops := newAppWindow(t)
	idle, follows := newAppWindow(t)
	before := jrnlRead(t)

	row := f.row
	row.Desc = "One more line in the journal"
	if err := f.app.PutTransaction(row); err != nil {
		t.Fatal(err)
	}
	if err := enc31Wait(t, func(done func(error)) {
		f.app.RequestDurable(func(result appstate.DurableResult) { done(result.Err) })
	}); err != nil {
		t.Fatal(err)
	}
	after := jrnlRead(t)
	if after.Values[datasetStoreKey] != before.Values[datasetStoreKey] {
		t.Fatal("it wrote a checkpoint, so this shows nothing about the journal")
	}
	if after.Values[datasetHeadKey] == before.Values[datasetHeadKey] || after.Values[datasetGenKey] == before.Values[datasetGenKey] {
		t.Error("a save into the journal leaves the head or the generation as it was")
	}

	mine := f.row
	mine.Desc = "Too late"
	if err := busy.PutTransaction(mine); err != nil {
		t.Fatal(err)
	}
	if err := stops.Save(t.Context()); !errors.Is(err, keep.ErrUnsaved) || stops.Status().State != settings.SavingStopped {
		t.Errorf("Save = %v, Status = %+v", err, stops.Status())
	}
	if now := jrnlRead(t); !maps.Equal(now.Values, after.Values) {
		t.Fatal("the new app wrote over a journal that it had not seen")
	}
	if err := follows.Elsewhere(t.Context()); err != nil {
		t.Fatal(err)
	}
	jrnlAssertRow(t, idle, row.ID, row.Desc)
}

// A household that cannot be read stays as it is until the person decides, and the original is kept.
func TestTheNewAppKeepsWhatItCannotRead(t *testing.T) {
	jrnlFixture(t)
	owner := jrnlRead(t).Values[datasetOwnerKey]
	solp22Batch(t, map[string]string{datasetStoreKey: "{", datasetCheckpointBackupKey: "{", datasetHeadKey: ""}, nil)
	a := jrnlApp(t)
	place := keep.NewPlace(browserdisk.Disk{}, nil)
	keeper := keep.New(place, keep.Options{})
	if _, err := keeper.Open(t.Context(), device.New(a, device.Options{Drawer: place})); err == nil {
		t.Fatal("it opens")
	}
	if err := keeper.Save(t.Context()); err == nil {
		t.Error("it saves")
	}
	if now := jrnlRead(t).Values[datasetStoreKey]; now != "{" {
		t.Fatalf("the household is now %.20q", now)
	}
	if err := keeper.StartOver(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := a.Store().Load(store.SampleDataset()); err != nil {
		t.Fatal(err)
	}
	if err := keeper.Save(t.Context()); err != nil {
		t.Fatal(err)
	}
	now := jrnlRead(t)
	if _, repair, err := recoverDatasetSnapshot(now); err != nil || repair || now.Values[datasetOwnerKey] != owner {
		t.Errorf("this app does not read the new household: repair %v, %v", repair, err)
	}
}
