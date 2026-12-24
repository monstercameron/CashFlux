// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backup"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/id"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/uistate"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

func nonEmptyPrefixKeys(t *testing.T, wsID string) []string {
	t.Helper()
	browserstore.Barrier()
	prefix := recordWorkspacePrefix(wsID)
	snap, err := browserstore.ReadSecureSnapshot(nil, []string{prefix})
	if err != nil {
		t.Fatalf("ReadSecureSnapshot(%s): %v", wsID, err)
	}
	var out []string
	for k, v := range snap.Values {
		if strings.HasPrefix(k, prefix) && v != "" {
			out = append(out, k)
		}
	}
	for k := range snap.Errors {
		if strings.HasPrefix(k, prefix) {
			out = append(out, k)
		}
	}
	return out
}

func waitForReload(t *testing.T, reloads <-chan struct{}, label string) {
	t.Helper()
	select {
	case <-reloads:
	case <-time.After(20 * time.Second):
		t.Fatalf("%s did not reload", label)
	}
	browserstore.Barrier()
}

func TestRestoreBackupClearsDamagedChainAndStrays(t *testing.T) {
	isolateDurableGlobals(t)

	empty, err := store.Export(store.EmptyDataset())
	if err != nil {
		t.Fatal(err)
	}

	t.Run("damaged record in middle of chain", func(t *testing.T) {
		fixture := solp22Journal(t)
		reloads := onReload(t)
		copies(t, nil)
		ws := recordWorkspace()

		// Append a valid batch whose record entry is invalid JSON so reading the chain fails.
		var prevHead datasetRecordHead
		if err := json.Unmarshal([]byte(browserstore.GetString(datasetHeadKey)), &prevHead); err != nil {
			t.Fatal(err)
		}
		curGen := readDatasetGen()
		curCkpt := browserstore.GetString(datasetStoreKey)
		nextGen := id.New()
		prefix := recordWorkspacePrefix(ws) + nextGen + ":"
		recKey := prefix + "0"
		batchKey := prefix + "batch"
		nodeBytes, _ := json.Marshal(datasetRecordNode{
			Parent:           prevHead.Tail,
			Keys:             []string{recKey},
			Generation:       nextGen,
			ParentGeneration: curGen,
			BaseHash:         checkpointHash(curCkpt),
			Workspace:        ws,
			From:             prevHead.Cursor,
			Through:          prevHead.Cursor + 1,
		})
		headBytes, _ := json.Marshal(datasetRecordHead{
			Version:    1,
			Workspace:  ws,
			BaseHash:   checkpointHash(curCkpt),
			Generation: nextGen,
			Tail:       batchKey,
			Cursor:     prevHead.Cursor + 1,
		})
		solp22Batch(t, map[string]string{
			recKey:         "{not-valid-json",
			batchKey:       string(nodeBytes),
			datasetHeadKey: string(headBytes),
			datasetGenKey:  nextGen,
		}, nil)
		datasetMyGen = nextGen

		applyBackup(backup.Envelope{
			Datasets:          []string{string(empty)},
			WorkspaceRegistry: browserstore.GetString(workspacesKey),
		})
		waitForReload(t, reloads, "restore over damaged record")

		if rem := nonEmptyPrefixKeys(t, ws); len(rem) != 0 {
			t.Fatalf("leftover record keys after restore over damaged record: %v", rem)
		}
		snap, err := readDurableDatasetSnapshot()
		if err != nil {
			t.Fatalf("readDurableDatasetSnapshot: %v", err)
		}
		_, _, repair, err := recoverDatasetSnapshotParsed(snap)
		if err != nil || repair {
			t.Fatalf("expected clean start after restore over damaged record, got repair=%v err=%v", repair, err)
		}
		_ = fixture
	})

	t.Run("unreadable head", func(t *testing.T) {
		solp22Journal(t)
		reloads := onReload(t)
		copies(t, nil)
		ws := recordWorkspace()

		solp22Batch(t, map[string]string{datasetHeadKey: "{corrupt-head-json"}, nil)

		applyBackup(backup.Envelope{
			Datasets:          []string{string(empty)},
			WorkspaceRegistry: browserstore.GetString(workspacesKey),
		})
		waitForReload(t, reloads, "restore over unreadable head")

		if rem := nonEmptyPrefixKeys(t, ws); len(rem) != 0 {
			t.Fatalf("leftover record keys after restore over unreadable head: %v", rem)
		}
		snap, err := readDurableDatasetSnapshot()
		if err != nil {
			t.Fatalf("readDurableDatasetSnapshot: %v", err)
		}
		_, _, repair, err := recoverDatasetSnapshotParsed(snap)
		if err != nil || repair {
			t.Fatalf("expected clean start after restore over unreadable head, got repair=%v err=%v", repair, err)
		}
	})

	t.Run("strays in open and another listed workspace", func(t *testing.T) {
		solp22Journal(t)
		withOtherWorkspace(t)
		reloads := onReload(t)
		copies(t, nil)
		openWS := recordWorkspace()
		openStray := recordWorkspacePrefix(openWS) + "open-stray:0"
		otherStray := recordWorkspacePrefix("other") + "other-stray:0"
		solp22Batch(t, map[string]string{
			openStray:  `{"table":"appkv","id":"open:stray","after":"x"}`,
			otherStray: `{"table":"appkv","id":"other:stray","after":"y"}`,
		}, nil)
		t.Cleanup(func() {
			solp22Batch(t, map[string]string{openStray: "", otherStray: ""}, nil)
		})

		applyBackup(backup.Envelope{
			Datasets:          []string{string(empty), string(empty)},
			WorkspaceRegistry: browserstore.GetString(workspacesKey),
		})
		waitForReload(t, reloads, "restore with strays in open and other")

		if rem := nonEmptyPrefixKeys(t, openWS); len(rem) != 0 {
			t.Fatalf("stray keys remained in open workspace after restore: %v", rem)
		}
		if rem := nonEmptyPrefixKeys(t, "other"); len(rem) != 0 {
			t.Fatalf("stray keys remained in other workspace after restore: %v", rem)
		}
		snap, err := readDurableDatasetSnapshot()
		if err != nil {
			t.Fatalf("readDurableDatasetSnapshot: %v", err)
		}
		_, _, repair, err := recoverDatasetSnapshotParsed(snap)
		if err != nil || repair {
			t.Fatalf("expected clean start without banner after restore, got repair=%v err=%v", repair, err)
		}
	})
}

func TestDeleteWorkspaceClearsAllRecordsForDeletedWorkspace(t *testing.T) {
	isolateDurableGlobals(t)

	t.Run("delete open workspace", func(t *testing.T) {
		solp22Journal(t)
		withOtherWorkspace(t)
		reloads := onReload(t)
		ws := recordWorkspace()
		stray := recordWorkspacePrefix(ws) + "del-open-stray:0"
		solp22Batch(t, map[string]string{stray: `{"table":"appkv","id":"d:1","after":"v"}`}, nil)
		t.Cleanup(func() { solp22Batch(t, map[string]string{stray: ""}, nil) })

		deleteWorkspace(ws)
		waitForReload(t, reloads, "delete open workspace")

		if rem := nonEmptyPrefixKeys(t, ws); len(rem) != 0 {
			t.Fatalf("deleted open workspace still has record keys: %v", rem)
		}
	})

	t.Run("delete non-open workspace atomically", func(t *testing.T) {
		solp22Journal(t)
		withOtherWorkspace(t)
		otherStray := recordWorkspacePrefix("other") + "del-other-stray:0"
		otherBatch := recordWorkspacePrefix("other") + "del-other-batch:batch"
		solp22Batch(t, map[string]string{
			otherStray: `{"table":"appkv","id":"d:2","after":"v"}`,
			otherBatch: `{"keys":["x"]}`,
		}, nil)
		t.Cleanup(func() {
			solp22Batch(t, map[string]string{otherStray: "", otherBatch: ""}, nil)
		})

		writes := writesByTransaction(t)
		deleteWorkspace("other")
		deadline := time.Now().Add(10 * time.Second)
		for loadRegistry().Has("other") && time.Now().Before(deadline) {
			time.Sleep(15 * time.Millisecond)
		}
		browserstore.Barrier()

		if loadRegistry().Has("other") {
			t.Fatal("other workspace still in registry after delete")
		}
		if got := browserstore.GetString(wsBlobKey("other")); got != "" {
			t.Fatalf("other workspace blob not cleared: %q", got)
		}
		if rem := nonEmptyPrefixKeys(t, "other"); len(rem) != 0 {
			t.Fatalf("deleted non-open workspace still has record keys: %v", rem)
		}
		sawAtomic := false
		for _, tx := range *writes {
			if tx[workspacesKey] && tx[wsBlobKey("other")] && tx[otherStray] && tx[otherBatch] {
				sawAtomic = true
				break
			}
		}
		if !sawAtomic {
			t.Fatalf("expected blob + registry + records in one transaction, saw writes=%v", *writes)
		}
	})
}

func TestSwitchWorkspaceWithDamagedChainSucceedsAndRecoversOnReturn(t *testing.T) {
	isolateDurableGlobals(t)
	solp22Journal(t)
	withOtherWorkspace(t)
	ws := recordWorkspace()

	// Break the head of the open workspace while keeping the open app hydrated.
	solp22Batch(t, map[string]string{datasetHeadKey: "{corrupt-head-for-switch"}, nil)
	beforeKeys := nonEmptyPrefixKeys(t, ws)
	if len(beforeKeys) == 0 {
		t.Fatal("fixture has no record keys to preserve")
	}

	reloads := onReload(t)
	switchWorkspace("other")
	waitForReload(t, reloads, "switch away with damaged chain")

	if got := loadRegistry().ActiveID; got != "other" {
		t.Fatalf("expected active workspace 'other', got %q", got)
	}
	afterKeys := nonEmptyPrefixKeys(t, ws)
	if len(afterKeys) != len(beforeKeys) {
		t.Fatalf("damaged workspace records were altered on switch away: before=%v after=%v", beforeKeys, afterKeys)
	}

	// Switch back to the original workspace and verify boot recovery offers recovery.
	switchWorkspace(ws)
	waitForReload(t, reloads, "switch back to workspace with damaged records")

	snap, err := readDurableDatasetSnapshot()
	if err != nil {
		t.Fatalf("readDurableDatasetSnapshot: %v", err)
	}
	_, _, repair, err := recoverDatasetSnapshotParsed(snap)
	if err != nil {
		t.Fatalf("recoverDatasetSnapshotParsed: %v", err)
	}
	if !repair {
		t.Fatal("expected repair=true on return to workspace with untouched damaged records")
	}
}

func TestRestoreBackupRefusedWhenSecondWindowSavesBetweenReadAndCommit(t *testing.T) {
	isolateDurableGlobals(t)
	fixture := solp22Journal(t)
	reloads := onReload(t)
	copies(t, nil)
	ws := recordWorkspace()

	win2Txn := fixture.row
	win2Txn.ID = "tx-win2-restore-race"
	win2Txn.Desc = "Second window save during restore"
	rawWin2, err := json.Marshal(win2Txn)
	if err != nil {
		t.Fatal(err)
	}
	var win2Gen string
	hookFired := false
	oldHook := workspaceCommitBeforeBatch
	t.Cleanup(func() { workspaceCommitBeforeBatch = oldHook })
	workspaceCommitBeforeBatch = func() {
		hookFired = true
		curGen := readDatasetGen()
		curHeadRaw := browserstore.GetString(datasetHeadKey)
		curCkpt := browserstore.GetString(datasetStoreKey)
		var prevHead datasetRecordHead
		if err := json.Unmarshal([]byte(curHeadRaw), &prevHead); err != nil {
			t.Errorf("unmarshal head: %v", err)
			return
		}
		win2Gen = id.New()
		prefix := recordWorkspacePrefix(ws) + win2Gen + ":"
		recKey := prefix + "0"
		batchKey := prefix + "batch"
		recBytes, _ := json.Marshal(store.RecordChange{Table: "transactions", ID: win2Txn.ID, After: rawWin2})
		nodeBytes, _ := json.Marshal(datasetRecordNode{
			Parent:           prevHead.Tail,
			Keys:             []string{recKey},
			Generation:       win2Gen,
			ParentGeneration: curGen,
			BaseHash:         checkpointHash(curCkpt),
			Workspace:        ws,
			From:             prevHead.Cursor,
			Through:          prevHead.Cursor + 1,
		})
		headBytes, _ := json.Marshal(datasetRecordHead{
			Version:    1,
			Workspace:  ws,
			BaseHash:   checkpointHash(curCkpt),
			Generation: win2Gen,
			Tail:       batchKey,
			Cursor:     prevHead.Cursor + 1,
		})
		if err := enc31Wait(t, func(done func(error)) {
			browserstore.SetSecureBatch(
				map[string]string{
					recKey:         string(recBytes),
					batchKey:       string(nodeBytes),
					datasetHeadKey: string(headBytes),
					datasetGenKey:  win2Gen,
				},
				map[string]string{datasetGenKey: curGen, datasetHeadKey: curHeadRaw},
				done,
			)
		}); err != nil {
			t.Errorf("second window write failed: %v", err)
		}
	}

	empty, err := store.Export(store.EmptyDataset())
	if err != nil {
		t.Fatal(err)
	}
	applyBackup(backup.Envelope{
		Datasets:          []string{string(empty)},
		WorkspaceRegistry: browserstore.GetString(workspacesKey),
	})
	deadline := time.Now().Add(15 * time.Second)
	for fixture.notice.Get().Text == "" && time.Now().Before(deadline) {
		time.Sleep(15 * time.Millisecond)
	}
	browserstore.Barrier()

	if !hookFired {
		t.Fatal("workspaceCommitBeforeBatch hook did not run")
	}
	if len(reloads) != 0 {
		t.Fatal("restore reloaded despite concurrent second-window write")
	}
	if got := fixture.notice.Get(); !got.Err || got.Text != uistate.T("bv6d1.replaceFailed") {
		t.Fatalf("unexpected notice after refused restore: %+v", got)
	}
	if suspendAutosave {
		t.Fatal("autosave remained suspended after refused restore")
	}
	if got := readDatasetGen(); got != win2Gen {
		t.Fatalf("generation changed despite refusal: got %q, want %q", got, win2Gen)
	}
	snap, err := readDurableDatasetSnapshot()
	if err != nil {
		t.Fatalf("readDurableDatasetSnapshot: %v", err)
	}
	portable, _, repair, err := recoverDatasetSnapshotParsed(snap)
	if err != nil || repair {
		t.Fatalf("expected clean snapshot with second window's data intact, repair=%v err=%v", repair, err)
	}
	solp22AssertRow(t, portable, win2Txn)
	solp22AssertRow(t, portable, fixture.row)
}

func TestSolp22IsolatesLeakedCapturedStateFromEarlierFixture(t *testing.T) {
	// Simulate an earlier shard test that mounted Toast + SyncPulse and left a
	// pending dataset persist failure without unmounting fibers on Cleanup.
	restore := uistate.ResetCaptured()
	t.Cleanup(restore)
	oldStaleLive, oldSyncLive, oldSyncActLive := staleDatasetNoticeLive, syncStatusCaptured, syncActivityCaptured
	oldStaleAtom, oldSyncAtom, oldSyncActAtom := staleDatasetNotice, capturedSyncRev, capturedSyncActivity
	t.Cleanup(func() {
		staleDatasetNotice, staleDatasetNoticeLive = oldStaleAtom, oldStaleLive
		capturedSyncRev, syncStatusCaptured = oldSyncAtom, oldSyncLive
		capturedSyncActivity, syncActivityCaptured = oldSyncActAtom, oldSyncActLive
	})

	leaked := render.New(t)
	leaked.Render(Body(ui.CreateElement(Toast), ui.CreateElement(SyncPulse)))
	leaked.Stabilize()
	uistate.ReportPersistFailure("dataset", func() {})
	leaked.Cleanup()

	t.Run("refused restore notice still reaches the new fixture", func(t *testing.T) {
		isolateDurableGlobals(t)
		fixture := solp22Journal(t)
		replacementFailed(errors.New("simulated concurrent save"))
		if got := fixture.notice.Get(); !got.Err || got.Text != uistate.T("bv6d1.replaceFailed") {
			t.Fatalf("refused restore notice = %+v, want error %q", got, uistate.T("bv6d1.replaceFailed"))
		}
	})
}
