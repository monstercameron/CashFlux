// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"encoding/json"
	"errors"
	"maps"
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/keep/browserdisk"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/saved"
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

// The list of workspaces, or whose the household is, lies on the device and cannot be decrypted (#695).
func TestTheNewAppWithoutARecordAboutTheHousehold(t *testing.T) {
	f := jrnlFixture(t)
	before := jrnlRead(t)
	solp22Batch(t, map[string]string{datasetCheckpointBackupKey: encodeCheckpointBackup(jrnlFixtureWorkspace, before.Values[datasetStoreKey])}, nil)
	spoil := func(key string) {
		t.Helper()
		origSnap, err := browserstore.ReadSecureSnapshotContext(t.Context(), []string{key}, nil)
		if err != nil {
			t.Fatal(err)
		}
		origRaw, hasOrigRaw := origSnap.EncodedRecord(key)
		t.Cleanup(func() {
			if hasOrigRaw {
				enc31RawRecord(t, key, origRaw)
			} else {
				jrnlRemoveFixtureRecords(t, []string{key})
			}
			browserstore.Reload(key)
		})
		// The ciphertext of another record does not open under this name.
		solp22Batch(t, map[string]string{key: "x"}, nil)
		contents, err := browserstore.ReadSecureSnapshotContext(t.Context(), []string{datasetStoreKey}, nil)
		if err != nil {
			t.Fatal(err)
		}
		other, _ := contents.EncodedRecord(datasetStoreKey)
		enc31RawRecord(t, key, other)
		browserstore.Reload(key)
	}

	spoil(workspacesKey)
	place := keep.NewPlace(browserdisk.Disk{}, nil)
	raw, err := place.Rescue(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var file saved.RecoveryCopy
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	if file.ProtectedRecords[workspacesKey] == "" || file.Checkpoint != before.Values[datasetStoreKey] || file.Head != before.Values[datasetHeadKey] {
		t.Error("the file has not everything")
	}
	a, _ := newAppWindow(t)
	jrnlAssertRow(t, a, f.row.ID, f.row.Desc)
	if list := loadRegistry(); list.ActiveID != jrnlFixtureWorkspace {
		t.Errorf("the new list is %+v", list)
	}

	// jrnlRead fails when it cannot read the owner.
	household := func() string {
		t.Helper()
		contents, err := browserstore.ReadSecureSnapshotContext(t.Context(), []string{datasetStoreKey}, nil)
		if err != nil || contents.Values[datasetStoreKey] == "" {
			t.Fatalf("the household cannot be read: %v", err)
		}
		return contents.Values[datasetStoreKey]
	}
	spoil(datasetOwnerKey)
	now := household()
	if _, err := place.Open(t.Context()); !errors.Is(err, keep.ErrOwner) {
		t.Errorf("Open = %v", err)
	}
	if err := place.StartOver(t.Context(), []byte("{}")); !errors.Is(err, keep.ErrOwner) {
		t.Errorf("StartOver = %v", err)
	}
	if household() != now {
		t.Error("the household was replaced")
	}
}
