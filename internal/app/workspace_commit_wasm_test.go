// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"syscall/js"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/applock"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/backup"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

// replacing are the actions that put another household in the place of the open one. each starts from
// two workspaces: "solp22-workspace", which is open, and "other".
func replacing(t *testing.T) map[string]func() {
	t.Helper()
	empty, err := store.Export(store.EmptyDataset())
	if err != nil {
		t.Fatal(err)
	}
	file, err := json.Marshal(wsExport{Version: wsExportVersion, Name: "Imported", Bundle: map[string]string{datasetStoreKey: string(empty)}})
	if err != nil {
		t.Fatal(err)
	}
	return map[string]func(){
		"switch":    func() { switchWorkspace("other") },
		"create":    func() { createWorkspace("New") },
		"duplicate": func() { duplicateWorkspace("Copy") },
		"import": func() {
			if !importWorkspace(file) {
				t.Error("a good file was refused")
			}
		},
		"delete": func() { deleteWorkspace("solp22-workspace") },
		"restore": func() {
			applyBackup(backup.Envelope{Datasets: []string{string(empty)}, WorkspaceRegistry: browserstore.GetString(workspacesKey)})
		},
	}
}

func withOtherWorkspace(t *testing.T) {
	t.Helper()
	other, err := store.Export(store.EmptyDataset())
	if err != nil {
		t.Fatal(err)
	}
	bundle, _ := json.Marshal(map[string]string{datasetStoreKey: string(other)})
	registry, _ := json.Marshal(loadRegistry().Add("other", "Other").SetActive("solp22-workspace"))
	solp22Batch(t, map[string]string{workspacesKey: string(registry), wsBlobKey("other"): string(bundle)}, nil)
	t.Cleanup(func() {
		blobs := map[string]string{}
		for _, key := range browserstore.Keys() {
			if strings.HasPrefix(key, wsBlobPrefix) {
				blobs[key] = ""
			}
		}
		solp22Batch(t, blobs, nil)
	})
}

func savedRecords() map[string]string {
	browserstore.Barrier()
	out := map[string]string{}
	for _, key := range browserstore.Keys() {
		if value := browserstore.GetString(key); value != "" {
			out[key] = value
		}
	}
	return out
}

// replaceable are the saved records that such an action replaces.
func replaceable() map[string]string {
	out := savedRecords()
	maps.DeleteFunc(out, func(key, _ string) bool {
		return key != datasetStoreKey && key != datasetHeadKey && key != datasetGenKey && key != workspacesKey && !strings.HasPrefix(key, wsBlobPrefix)
	})
	return out
}

// onReload counts the reloads that end such an action, and reports each on the channel.
func onReload(t *testing.T) <-chan struct{} {
	t.Helper()
	old, done := js.Global().Get("location"), make(chan struct{}, 8)
	reload := js.FuncOf(func(js.Value, []js.Value) any {
		done <- struct{}{}
		return nil
	})
	location := js.Global().Get("Object").New()
	location.Set("reload", reload)
	js.Global().Set("location", location)
	t.Cleanup(func() { js.Global().Set("location", old); reload.Release() })
	return done
}

// writesByTransaction notes, until the test ends, which records each transaction writes or deletes.
func writesByTransaction(t *testing.T) *[]map[string]bool {
	t.Helper()
	prototype, transactions, writes := objectStores(t), []js.Value{}, []map[string]bool{}
	for method, position := range map[string]int{"put": 1, "delete": 0} {
		original := prototype.Get(method)
		hook := js.FuncOf(func(this js.Value, args []js.Value) any {
			if len(args) > position && args[position].Type() == js.TypeString {
				transaction := this.Get("_tx")
				at := slices.IndexFunc(transactions, transaction.Equal)
				if at < 0 {
					at = len(transactions)
					transactions, writes = append(transactions, transaction), append(writes, map[string]bool{})
				}
				writes[at][args[position].String()] = true
			}
			rest := make([]any, len(args))
			for i, arg := range args {
				rest[i] = arg
			}
			return original.Call("call", append([]any{this}, rest...)...)
		})
		prototype.Set(method, hook)
		t.Cleanup(func() { prototype.Set(method, original); hook.Release() })
	}
	return &writes
}

// inOneTransaction checks that the list of workspaces, the household and the other workspaces were stored
// together. In two steps the app could stop between them, with the one household in the place of the other.
func inOneTransaction(t *testing.T, writes []map[string]bool) {
	t.Helper()
	replaced := 0
	for _, written := range writes {
		if !written[workspacesKey] {
			for key := range written {
				if strings.HasPrefix(key, wsBlobPrefix) {
					t.Errorf("%s was stored apart from the list of workspaces", key)
				}
			}
			continue
		}
		replaced++
		for _, key := range []string{datasetStoreKey, datasetHeadKey, datasetGenKey} {
			if !written[key] {
				t.Errorf("%s was not stored together with the list of workspaces", key)
			}
		}
	}
	if replaced != 1 {
		t.Errorf("the list of workspaces was stored %d times", replaced)
	}
}

// When the browser cannot save, nothing has changed and the open household is saved as before (#651).
func TestAFailedReplacementLeavesTheHouseholdSaving(t *testing.T) {
	isolateDurableGlobals(t)
	for name := range replacing(t) {
		t.Run(name, func(t *testing.T) {
			fixture := solp22Journal(t)
			withOtherWorkspace(t)
			reloads := onReload(t)
			copies(t, nil) // the copy before a restore works, and what comes after it fails
			before := replaceable()
			failed := solp23FailPut(t, workspacesKey) // and not just the next write, which another timer can make
			replacing(t)[name]()
			// commitThenReload verifies the journal chain off the callback stack
			// before queueing SetSecureBatch, so wait for the failure notice.
			deadline := time.Now().Add(15 * time.Second)
			for (!*failed || fixture.notice.Get().Text == "") && time.Now().Before(deadline) {
				time.Sleep(10 * time.Millisecond)
			}
			browserstore.Barrier()
			if !*failed {
				t.Fatal("the write did not fail")
			}
			if after := replaceable(); !maps.Equal(after, before) {
				t.Error("a part of it was saved")
			}
			if got := fixture.notice.Get(); !got.Err || got.Text != uistate.T("bv6d1.replaceFailed") {
				t.Errorf("the person is told %+v", got)
			}
			if suspendAutosave {
				t.Fatal("nothing is saved any more")
			}
			row := fixture.row
			row.Desc = "Typed after the failure"
			if err := fixture.app.PutTransaction(row); err != nil {
				t.Fatal(err)
			}
			if err := enc31Wait(t, func(done func(error)) {
				fixture.app.RequestDurable(func(result appstate.DurableResult) { done(result.Err) })
			}); err != nil {
				t.Fatal(err)
			}
			solp22Reload(t, row)
			if len(reloads) != 0 {
				t.Error("the page was reloaded")
			}
		})
	}
}

// The page reloads once, after everything was saved, and the household that was open is kept whole.
func TestAReplacementIsSavedBeforeTheReload(t *testing.T) {
	isolateDurableGlobals(t)
	for name := range replacing(t) {
		t.Run(name, func(t *testing.T) {
			fixture := solp22Journal(t)
			withOtherWorkspace(t)
			reloads := onReload(t)
			copies(t, nil)
			generation, writes := datasetMyGen, writesByTransaction(t)
			fixture.row.Desc = "Typed just before"
			if err := fixture.app.PutTransaction(fixture.row); err != nil {
				t.Fatal(err)
			}
			replacing(t)[name]()
			select {
			case <-reloads:
			case <-time.After(30 * time.Second):
				t.Fatal("the page was not reloaded")
			}
			browserstore.Barrier()
			if datasetMyGen == generation || readDatasetGen() != datasetMyGen || !suspendAutosave || len(reloads) != 0 {
				t.Error("this page could still save the old household over the new one")
			}
			inOneTransaction(t, *writes)
			open, _, err := materializeLocalDataset()
			if err != nil {
				t.Fatal(err)
			}
			if name == "duplicate" {
				solp22AssertRow(t, open, fixture.row)
			} else if ds, err := store.Import([]byte(open)); err != nil || len(ds.Transactions) != 0 {
				t.Errorf("the open household has %d transactions, %v", len(ds.Transactions), err)
			}
			active := loadRegistry().ActiveID
			switch name {
			case "restore", "delete":
				if name == "delete" && (active != "other" || loadRegistry().Has("solp22-workspace")) {
					t.Errorf("%q is open after deleting", active)
				}
				return
			case "switch":
				if active != "other" {
					t.Errorf("%q is open", active)
				}
			default:
				if active == "other" || active == "solp22-workspace" || len(loadRegistry().Workspaces) != 3 {
					t.Errorf("%q is open among %+v", active, loadRegistry())
				}
			}
			solp22AssertRow(t, loadBlob("solp22-workspace")[datasetStoreKey], fixture.row)
		})
	}
}

// A backup leads to no server. Each workspace keeps the connection that it has here, and one that is new
// here has none.
func TestARestoreKeepsTheConnections(t *testing.T) {
	isolateDurableGlobals(t)
	solp22Journal(t)
	withOtherWorkspace(t)
	connected := func(code string) string {
		ds := store.EmptyDataset()
		ds.SettingsKV = map[string]string{prefsKey: `{"serverUrl":"https://money.example.test","serverToken":"` + code + `"}`}
		data, err := store.Export(ds)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	bundle, _ := json.Marshal(map[string]string{datasetStoreKey: connected("code-of-other")})
	solp22Batch(t, map[string]string{wsBlobKey("other"): string(bundle)}, nil)
	if err := appstate.Default.SetSettingKV(prefsKey, `{"serverUrl":"https://money.example.test","serverToken":"code-of-open"}`); err != nil {
		t.Fatal(err)
	}
	registry, _ := json.Marshal(loadRegistry().Add("new", "New"))
	reloads := onReload(t)
	copies(t, nil)
	applyBackup(backup.Envelope{
		Datasets: []string{connected("code-in-file"), connected("code-in-file"), connected("code-in-file")}, WorkspaceRegistry: string(registry),
	})
	select {
	case <-reloads:
	case <-time.After(30 * time.Second):
		t.Fatal("the page was not reloaded")
	}
	browserstore.Barrier()
	open, _, err := materializeLocalDataset()
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct{ saved, code string }{
		"open": {string(open), "code-of-open"}, "other": {loadBlob("other")[datasetStoreKey], "code-of-other"}, "new": {loadBlob("new")[datasetStoreKey], ""},
	} {
		if c.saved == "" || strings.Contains(c.saved, "code-in-file") || !strings.Contains(c.saved, c.code) || c.code == "" && strings.Contains(c.saved, "serverToken") {
			t.Errorf("%s: %s", name, c.saved)
		}
	}
}

// Whatever saves the household whole clears the changes that were saved one by one before. Left behind,
// they made the next start say that saved data could not be read.
func TestSavingTheHouseholdWholeLeavesNoOldChanges(t *testing.T) {
	isolateDurableGlobals(t)
	const passcode = "whole-save-passcode"
	config := applock.Config{}.WithPasscode(passcode, "whole-save-salt", 0, "")
	for name, save := range map[string]func(*testing.T, solp22Fixture){
		"cloud settings": func(t *testing.T, fixture solp22Fixture) {
			next := prefs.Default()
			next.WeekStart = prefs.WeekMonday
			if err := enc31Wait(t, func(done func(error)) { cloudCommitPreferences(fixture.atom, next, done) }); err != nil {
				t.Fatal(err)
			}
		},
		"App Lock": func(t *testing.T, _ solp22Fixture) {
			if err := runSecureLockTransition(passcode, config, true); err != nil {
				t.Fatal(err)
			}
		},
		"an App Lock change finished at the next start": func(t *testing.T, _ solp22Fixture) {
			prepared, err := prepareSecureLockTransition(passcode, config, true)
			if err != nil {
				t.Fatal(err)
			}
			raw, _ := json.Marshal(prepared)
			solp22Batch(t, map[string]string{secureLockTransitionKey: string(raw)}, nil)
			if _, changed, err := recoverSecureLockTransition(); err != nil || !changed {
				t.Fatalf("the change was not finished: %v, %v", changed, err)
			}
		},
		"restore": func(t *testing.T, _ solp22Fixture) {
			reloads := onReload(t)
			copies(t, nil)
			replacing(t)["restore"]()
			select {
			case <-reloads:
			case <-time.After(30 * time.Second):
				t.Fatal("the page was not reloaded")
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			fixture := solp22Journal(t)
			withOtherWorkspace(t)
			if len(changeRecords("solp22-workspace")) == 0 {
				t.Fatal("no change was saved by itself, so this test shows nothing")
			}
			save(t, fixture)
			browserstore.Barrier()
			if left := changeRecords("solp22-workspace"); len(left) != 0 {
				t.Errorf("%d old changes are left", len(left))
			}
			if head := browserstore.GetString(datasetHeadKey); head != "" {
				t.Errorf("the household was not saved whole: %s", head)
			}
		})
	}
}

// Creating a workspace while this tab already has an autosave in flight waits for
// that autosave to settle instead of tripping a generation mismatch on itself.
func TestReplacementWaitsForInFlightAutosave(t *testing.T) {
	isolateDurableGlobals(t)
	fixture := solp22Journal(t)
	withOtherWorkspace(t)
	reloads := onReload(t)
	fixture.row.Desc = "Saved right as workspace is created"
	if err := fixture.app.PutTransaction(fixture.row); err != nil {
		t.Fatal(err)
	}
	saveDone := make(chan appstate.DurableResult, 1)
	fixture.app.RequestDurable(func(result appstate.DurableResult) { saveDone <- result })
	// Start workspace creation immediately while the autosave above is still in flight.
	createWorkspace("During Save")
	select {
	case <-reloads:
	case <-time.After(30 * time.Second):
		t.Fatal("workspace creation did not finish and reload after the in-flight autosave settled")
	}
	select {
	case <-saveDone:
	case <-time.After(5 * time.Second):
		t.Fatal("in-flight autosave waiter did not settle")
	}
	browserstore.Barrier()
	if left := changeRecords("solp22-workspace"); len(left) != 0 {
		t.Errorf("%d superseded journal records remained after workspace creation", len(left))
	}
	if active := loadRegistry().ActiveID; active == "solp22-workspace" || active == "other" {
		t.Errorf("unexpected active workspace %q after createWorkspace", active)
	}
	solp22AssertRow(t, loadBlob("solp22-workspace")[datasetStoreKey], fixture.row)
}

// If an in-flight autosave never settles, workspace replacement aborts after
// workspaceWaitTimeout, restores saving, tells the person, and ignores a late callback.
func TestReplacementTimesOutIfInFlightAutosaveNeverSettles(t *testing.T) {
	isolateDurableGlobals(t)
	fixture := solp22Journal(t)
	withOtherWorkspace(t)
	reloads := onReload(t)
	before := replaceable()
	oldTimeout := workspaceWaitTimeout
	workspaceWaitTimeout = 30 * time.Millisecond
	t.Cleanup(func() { workspaceWaitTimeout = oldTimeout })

	var stalled func()
	onAutosaveIdle = func(fn func()) { stalled = fn }

	createWorkspace("Stalled Save")
	if stalled == nil {
		t.Fatal("commitThenReload did not wait on onAutosaveIdle")
	}
	time.Sleep(80 * time.Millisecond)
	browserstore.Barrier()
	if after := replaceable(); !maps.Equal(after, before) {
		t.Error("workspace records changed despite autosave timeout")
	}
	if got := fixture.notice.Get(); !got.Err || got.Text != uistate.T("bv6d1.replaceFailed") {
		t.Errorf("unexpected notice after timeout: %+v", got)
	}
	if suspendAutosave {
		t.Fatal("autosave remained suspended after timeout")
	}
	if len(reloads) != 0 {
		t.Error("the page reloaded despite autosave timeout")
	}
	// A late callback from the hung autosave must not replace or reload.
	stalled()
	browserstore.Barrier()
	if after := replaceable(); !maps.Equal(after, before) {
		t.Error("late autosave callback replaced workspace records after timeout")
	}
	if len(reloads) != 0 {
		t.Error("late autosave callback reloaded the page after timeout")
	}
	// Ongoing edits continue saving normally.
	row := fixture.row
	row.Desc = "Saved after replacement timeout"
	if err := fixture.app.PutTransaction(row); err != nil {
		t.Fatal(err)
	}
	if err := enc31Wait(t, func(done func(error)) {
		fixture.app.RequestDurable(func(result appstate.DurableResult) { done(result.Err) })
	}); err != nil {
		t.Fatal(err)
	}
	solp22Reload(t, row)
}
