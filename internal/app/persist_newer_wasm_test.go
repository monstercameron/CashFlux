// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"syscall/js"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/store"
)

// householdOf returns the records in which the household lies, without copies and settings.
func householdOf(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for key, value := range jrnlRead(t).Values {
		if value != "" && (key == datasetStoreKey || key == datasetHeadKey || key == datasetGenKey || key == datasetCheckpointBackupKey || strings.HasPrefix(key, recordWorkspacePrefix(jrnlFixtureWorkspace))) {
			out[key] = value
		}
	}
	return out
}

// A newer CashFlux has saved the household. This one may be open in another tab at that moment, or start
// afterwards from the browser's cache. It overwrites nothing in either case, and what a person gives up
// with "Start fresh" stays on the device as a copy.
func TestThisAppKeepsWhatANewerOneSaved(t *testing.T) {
	f := jrnlFixture(t)
	enc31FakeDocument(t)
	// The tab that was open locks its controls. This page has none.
	none := js.FuncOf(func(js.Value, []js.Value) any { return js.Global().Get("Array").New() })
	t.Cleanup(none.Release)
	js.Global().Get("document").Set("querySelectorAll", none)
	quarantined, pending, raw, available := datasetQuarantined, quarantinePending, quarantineRaw, quarantineAvailable
	t.Cleanup(func() {
		datasetQuarantined, quarantinePending, quarantineRaw, quarantineAvailable = quarantined, pending, raw, available
	})

	data, err := f.app.ExportJSONRedacted()
	if err != nil {
		t.Fatal(err)
	}
	var later map[string]json.RawMessage
	if err := json.Unmarshal(data, &later); err != nil {
		t.Fatal(err)
	}
	later["schemaVersion"], later["debtMarks"] = json.RawMessage(fmt.Sprint(store.SchemaVersion+1)), json.RawMessage(`["only the newer one knows this"]`)
	inner, err := json.Marshal(later)
	if err != nil {
		t.Fatal(err)
	}
	checkpoint := fmt.Sprintf(`{"schemaVersion":%d,"cashfluxRecordCheckpoint":1,"generation":"later","dataset":%s}`, store.SchemaVersion+2, inner)
	backup, err := json.Marshal(map[string]string{"workspace": jrnlFixtureWorkspace, "checkpoint": checkpoint})
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]string{datasetStoreKey: checkpoint, datasetGenKey: "later", datasetHeadKey: "", datasetCheckpointBackupKey: string(backup)}
	for key := range householdOf(t) {
		if strings.HasPrefix(key, recordWorkspacePrefix(jrnlFixtureWorkspace)) {
			values[key] = ""
		}
	}
	solp22Batch(t, values, nil)
	want := householdOf(t)

	save := func(a *appstate.App) error {
		row := f.row
		row.Desc = "Too late"
		if err := a.PutTransaction(row); err != nil {
			t.Fatal(err)
		}
		return enc31Wait(t, func(done func(error)) {
			a.RequestDurable(func(result appstate.DurableResult) { done(result.Err) })
		})
	}
	if err := save(f.app); !errors.Is(err, appstate.ErrStaleDataset) {
		t.Errorf("the tab that was open says %v", err)
	}
	if !maps.Equal(want, householdOf(t)) {
		t.Fatal("the tab that was open wrote over the newer household")
	}
	f.app.SetDurableWriter(nil)

	loaded := jrnlApp(t)
	if err := loaded.Store().Load(jrnlDataset()); err != nil {
		t.Fatal(err)
	}
	appstate.Default = loaded
	staleDatasetBlocked, suspendAutosave = false, false // a page that loads starts like this
	hydrateDataset()
	for range 100 {
		if browserstore.Barrier(); !quarantinePending {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !datasetQuarantined || !autosaveBlocked() {
		t.Fatalf("after a start it saves: quarantined %v, blocked %v", datasetQuarantined, autosaveBlocked())
	}
	_, force := newDatasetAutosave(loaded, browserstore.SetSecureBatch, nil)
	force()
	browserstore.Barrier()
	if !maps.Equal(want, householdOf(t)) {
		t.Fatal("it wrote over the newer household after a start")
	}

	resave := resaveDataset
	t.Cleanup(func() { resaveDataset = resave })
	resaveDataset = nil
	startFreshConfirmed()
	if err := save(loaded); err != nil {
		t.Fatalf("after Start fresh nothing is saved: %v", err)
	}
	if browserstore.GetString(datasetStoreKey) == checkpoint {
		t.Error("Start fresh leaves the household in its place")
	}
	kept := false
	for _, record := range quarantineRecords() {
		var copy struct{ Values map[string]string }
		kept = kept || strings.Contains(string(record.Raw), "only the newer one knows this") && (json.Unmarshal(record.Raw, &copy) == nil)
	}
	if !kept {
		t.Fatal("what the newer one saved is gone")
	}
}
