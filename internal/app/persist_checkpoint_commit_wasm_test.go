// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"syscall/js"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/applock"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/id"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/workspace"
)

func nonEmptyWorkspaceRecordKeys(snap durableDatasetSnapshot) []string {
	prefix := recordWorkspacePrefix(snap.workspace)
	var keys []string
	for k, v := range snap.Values {
		if strings.HasPrefix(k, prefix) && v != "" {
			keys = append(keys, k)
		}
	}
	return keys
}

func assertCleanBootAfterReplacement(t *testing.T, wantRow domain.Transaction) store.Dataset {
	t.Helper()
	snap, err := readDurableDatasetSnapshot()
	if err != nil {
		t.Fatalf("readDurableDatasetSnapshot: %v", err)
	}
	portable, _, repair, err := recoverDatasetSnapshotParsed(snap)
	if err != nil {
		t.Fatalf("recoverDatasetSnapshotParsed: %v", err)
	}
	if repair {
		t.Fatalf("boot recovery flagged repair=true (would show 'We couldn't read your saved data' banner); remaining record keys=%v", nonEmptyWorkspaceRecordKeys(snap))
	}
	if rem := nonEmptyWorkspaceRecordKeys(snap); len(rem) != 0 {
		t.Fatalf("superseded journal keys still non-empty after checkpoint replacement: %v", rem)
	}
	return solp22AssertRow(t, portable, wantRow)
}

func assertOnlyStrayRecordRemains(t *testing.T, strayKey, strayVal string) {
	t.Helper()
	snap, err := readDurableDatasetSnapshot()
	if err != nil {
		t.Fatalf("readDurableDatasetSnapshot: %v", err)
	}
	rem := nonEmptyWorkspaceRecordKeys(snap)
	if len(rem) != 1 || rem[0] != strayKey {
		t.Fatalf("expected ONLY stray record outside chain to remain, got %v", rem)
	}
	if snap.Values[strayKey] != strayVal {
		t.Fatalf("stray record content changed: got %q, want %q", snap.Values[strayKey], strayVal)
	}
	_, _, repair, err := recoverDatasetSnapshotParsed(snap)
	if err != nil {
		t.Fatalf("recoverDatasetSnapshotParsed: %v", err)
	}
	if !repair {
		t.Fatal("expected repair=true (recovery banner) when a record outside the chain remains")
	}
}

func TestCloudCommitPreferencesClearsVerifiedChainAndAvoidsBanner(t *testing.T) {
	isolateDurableGlobals(t)
	fixture := solp22Journal(t)

	next := prefs.Default()
	next.WeekStart = prefs.WeekMonday
	if err := enc31Wait(t, func(done func(error)) {
		cloudCommitPreferences(fixture.atom, next, done)
	}); err != nil {
		t.Fatalf("cloudCommitPreferences: %v", err)
	}

	ds := assertCleanBootAfterReplacement(t, fixture.row)
	var got prefs.Prefs
	if err := json.Unmarshal([]byte(ds.SettingsKV["cashflux:prefs"]), &got); err != nil || got.WeekStart != next.WeekStart {
		t.Fatalf("reloaded prefs = %+v, err=%v", got, err)
	}
}

func TestCloudCommitPreferencesPreservesRecordOutsideChainAndKeepsRecoveryBanner(t *testing.T) {
	isolateDurableGlobals(t)
	fixture := solp22Journal(t)

	ws := recordWorkspace()
	strayKey := recordWorkspacePrefix(ws) + "stray-outside-chain:0"
	strayVal := `{"table":"appkv","id":"stray:key","after":"kept-outside-chain"}`
	solp22Batch(t, map[string]string{strayKey: strayVal}, nil)

	next := prefs.Default()
	next.WeekStart = prefs.WeekMonday
	if err := enc31Wait(t, func(done func(error)) {
		cloudCommitPreferences(fixture.atom, next, done)
	}); err != nil {
		t.Fatalf("cloudCommitPreferences: %v", err)
	}

	assertOnlyStrayRecordRemains(t, strayKey, strayVal)
}

func TestCloudCommitPreferencesRefusesAndRetriesWhenSecondWindowAddsRecord(t *testing.T) {
	isolateDurableGlobals(t)
	fixture := solp22Journal(t)

	ws := recordWorkspace()
	secondWinTxn := fixture.row
	secondWinTxn.ID = "tx-second-window-1"
	secondWinTxn.Desc = "Added by second window in between"
	rawSecondTxn, err := json.Marshal(secondWinTxn)
	if err != nil {
		t.Fatal(err)
	}

	var attempts int
	oldHook := cloudCommitBeforeBatch
	t.Cleanup(func() { cloudCommitBeforeBatch = oldHook })
	cloudCommitBeforeBatch = func(attempt int) {
		attempts++
		if attempt != 0 {
			return
		}
		curGen := readDatasetGen()
		curHeadRaw := browserstore.GetString(datasetHeadKey)
		curCkpt := browserstore.GetString(datasetStoreKey)
		var prevHead datasetRecordHead
		if err := json.Unmarshal([]byte(curHeadRaw), &prevHead); err != nil {
			t.Errorf("unmarshal head for second window: %v", err)
			return
		}
		win2Gen := id.New()
		prefix := recordWorkspacePrefix(ws) + win2Gen + ":"
		recKey := prefix + "0"
		batchKey := prefix + "batch"
		change := store.RecordChange{Table: "transactions", ID: secondWinTxn.ID, After: rawSecondTxn}
		recBytes, _ := json.Marshal(change)
		node := datasetRecordNode{
			Parent:           prevHead.Tail,
			Keys:             []string{recKey},
			Generation:       win2Gen,
			ParentGeneration: curGen,
			BaseHash:         checkpointHash(curCkpt),
			Workspace:        ws,
			From:             prevHead.Cursor,
			Through:          prevHead.Cursor + 1,
		}
		nodeBytes, _ := json.Marshal(node)
		nextHead := datasetRecordHead{
			Version:    1,
			Workspace:  ws,
			BaseHash:   checkpointHash(curCkpt),
			Generation: win2Gen,
			Tail:       batchKey,
			Cursor:     node.Through,
		}
		nextHeadBytes, _ := json.Marshal(nextHead)
		if err := enc31Wait(t, func(done func(error)) {
			browserstore.SetSecureBatch(
				map[string]string{
					recKey:         string(recBytes),
					batchKey:       string(nodeBytes),
					datasetHeadKey: string(nextHeadBytes),
					datasetGenKey:  win2Gen,
				},
				map[string]string{
					datasetGenKey:  curGen,
					datasetHeadKey: curHeadRaw,
				},
				done,
			)
		}); err != nil {
			t.Errorf("second window write failed: %v", err)
		}
	}

	next := prefs.Default()
	next.WeekStart = prefs.WeekMonday
	if err := enc31Wait(t, func(done func(error)) {
		cloudCommitPreferences(fixture.atom, next, done)
	}); err != nil {
		t.Fatalf("cloudCommitPreferences should have retried and succeeded, got: %v", err)
	}
	if attempts < 2 {
		t.Fatalf("expected attempt 0 to be refused and retried (attempts=%d, want >= 2)", attempts)
	}

	ds := assertCleanBootAfterReplacement(t, fixture.row)
	foundWin2 := false
	for _, tx := range ds.Transactions {
		if tx.ID == secondWinTxn.ID && tx.Desc == secondWinTxn.Desc {
			foundWin2 = true
		}
	}
	if !foundWin2 {
		t.Fatal("retried checkpoint lost the record added by the second window")
	}
	var got prefs.Prefs
	if err := json.Unmarshal([]byte(ds.SettingsKV["cashflux:prefs"]), &got); err != nil || got.WeekStart != next.WeekStart {
		t.Fatalf("reloaded prefs = %+v, err=%v", got, err)
	}
}

func TestCloudCommitPreferencesCrashBetweenEveryStepLeavesCompleteData(t *testing.T) {
	isolateDurableGlobals(t)

	t.Run("crash before commit keeps old checkpoint and verified chain intact", func(t *testing.T) {
		fixture := solp22Journal(t)
		js.Global().Get("__fakeIDB").Call("failNextWrite", "AbortError")
		next := prefs.Default()
		next.WeekStart = prefs.WeekMonday
		if err := enc31Wait(t, func(done func(error)) {
			cloudCommitPreferences(fixture.atom, next, done)
		}); err == nil {
			t.Fatal("expected write failure to abort commit")
		}
		snap, err := readDurableDatasetSnapshot()
		if err != nil {
			t.Fatalf("readDurableDatasetSnapshot: %v", err)
		}
		portable, _, repair, err := recoverDatasetSnapshotParsed(snap)
		if err != nil {
			t.Fatalf("recoverDatasetSnapshotParsed: %v", err)
		}
		if repair {
			t.Fatal("crash before commit triggered unexpected repair=true")
		}
		solp22AssertRow(t, portable, fixture.row)
	})

	t.Run("crash right after commit leaves new checkpoint complete with zero unchained records", func(t *testing.T) {
		fixture := solp22Journal(t)
		next := prefs.Default()
		next.WeekStart = prefs.WeekMonday
		if err := enc31Wait(t, func(done func(error)) {
			cloudCommitPreferences(fixture.atom, next, done)
		}); err != nil {
			t.Fatalf("cloudCommitPreferences: %v", err)
		}
		reopened, err := appstate.New(io.Discard, false)
		if err != nil {
			t.Fatalf("appstate.New: %v", err)
		}
		prevDefault := appstate.Default
		appstate.Default = reopened
		t.Cleanup(func() {
			appstate.Default = prevDefault
			_ = reopened.Store().Close()
		})
		quarantineAvailable = false
		snap, err := readDurableDatasetSnapshot()
		if err != nil {
			t.Fatalf("readDurableDatasetSnapshot: %v", err)
		}
		if err := hydrateDurableDataset(reopened, snap); err != nil {
			t.Fatalf("hydrateDurableDataset: %v", err)
		}
		if quarantineAvailable {
			t.Fatal("reopened app set quarantineAvailable=true after atomic commit")
		}
		found := false
		for _, tx := range reopened.Transactions() {
			if tx.ID == fixture.row.ID && tx.Desc == fixture.row.Desc {
				found = true
			}
		}
		if !found {
			t.Fatal("reopened app lost journaled row")
		}
		rawPrefs, _ := reopened.GetSettingKV("cashflux:prefs")
		var got prefs.Prefs
		if err := json.Unmarshal([]byte(rawPrefs), &got); err != nil || got.WeekStart != next.WeekStart {
			t.Fatalf("reopened prefs = %+v, err=%v", got, err)
		}
	})
}

func TestCommitLiveAppliedCheckpointClearsVerifiedChainAndPreservesLocalChange(t *testing.T) {
	isolateDurableGlobals(t)

	t.Run("local unsent edit stays in new checkpoint on ApplyRemoteChanges", func(t *testing.T) {
		fixture := solp22Journal(t)
		scope := conflictcheckpoint.Scope{
			ServerID:    "srv-live-ckpt",
			AccountID:   "acct-live-ckpt",
			WorkspaceID: recordWorkspace(),
		}

		remoteTxn := fixture.row
		remoteTxn.ID = "tx-remote-live-1"
		remoteTxn.Desc = "Remote transaction applied live"
		rawRemote, err := json.Marshal(remoteTxn)
		if err != nil {
			t.Fatal(err)
		}
		adapter := v2LocalDatasetAdapter{scope: scope}
		if err := adapter.ApplyRemoteChanges([]store.RecordChange{
			{Table: "transactions", ID: remoteTxn.ID, After: rawRemote},
		}, nil); err != nil {
			t.Fatalf("ApplyRemoteChanges: %v", err)
		}

		ds := assertCleanBootAfterReplacement(t, fixture.row)
		foundRemote := false
		for _, tx := range ds.Transactions {
			if tx.ID == remoteTxn.ID && tx.Desc == remoteTxn.Desc {
				foundRemote = true
			}
		}
		if !foundRemote {
			t.Fatal("new checkpoint lost the applied remote change")
		}
	})

	t.Run("local unsent edit stays in conflict copy before ApplyRemoteSnapshot clears journal", func(t *testing.T) {
		fixture := solp22Journal(t)
		scope := conflictcheckpoint.Scope{
			ServerID:    "srv-live-conflict",
			AccountID:   "acct-live-conflict",
			WorkspaceID: recordWorkspace(),
		}

		localComplete, err := fixture.app.ExportJSONRedacted()
		if err != nil {
			t.Fatalf("ExportJSONRedacted: %v", err)
		}
		remoteDS := store.EmptyDataset()
		remoteTxn := fixture.row
		remoteTxn.ID = "tx-remote-snap-1"
		remoteTxn.Desc = "Authoritative remote snapshot transaction"
		remoteDS.Transactions = []domain.Transaction{remoteTxn}
		remoteJSON, err := store.Export(remoteDS)
		if err != nil {
			t.Fatalf("store.Export: %v", err)
		}
		if err := saveV2ConflictArchive(context.Background(), scope, localComplete, remoteJSON); err != nil {
			t.Fatalf("saveV2ConflictArchive: %v", err)
		}

		adapter := v2LocalDatasetAdapter{scope: scope}
		if err := adapter.ApplyRemoteSnapshot(remoteJSON); err != nil {
			t.Fatalf("ApplyRemoteSnapshot: %v", err)
		}

		assertCleanBootAfterReplacement(t, remoteTxn)

		items, _, err := v2ArchiveIndex(scope)
		if err != nil || len(items) == 0 {
			t.Fatalf("v2ArchiveIndex = %v, %v; want preserved conflict archive", items, err)
		}
		rawArchive := lsGet(v2ArchiveScopeKey(v2ArchiveDataPrefix, scope) + ":" + items[len(items)-1].ID)
		var archived v2ConflictArchive
		if err := json.Unmarshal([]byte(rawArchive), &archived); err != nil {
			t.Fatalf("unmarshal conflict archive: %v", err)
		}
		solp22AssertRow(t, string(archived.Local), fixture.row)
	})

	t.Run("record outside verified chain stays untouched and keeps recovery banner", func(t *testing.T) {
		fixture := solp22Journal(t)
		ws := recordWorkspace()
		strayKey := recordWorkspacePrefix(ws) + "live-stray-outside:0"
		strayVal := `{"table":"appkv","id":"live:stray","after":"keep-me"}`
		solp22Batch(t, map[string]string{strayKey: strayVal}, nil)

		scope := conflictcheckpoint.Scope{
			ServerID:    "srv-live-stray",
			AccountID:   "acct-live-stray",
			WorkspaceID: ws,
		}
		if err := commitLiveAppliedCheckpoint(fixture.app, scope); err != nil {
			t.Fatalf("commitLiveAppliedCheckpoint: %v", err)
		}
		assertOnlyStrayRecordRemains(t, strayKey, strayVal)
	})
}

func TestSisterCallerSaveSyncedDatasetClearsVerifiedChain(t *testing.T) {
	isolateDurableGlobals(t)

	t.Run("clears verified chain", func(t *testing.T) {
		fixture := solp22Journal(t)
		ws := recordWorkspace()
		data, err := fixture.app.ExportJSONRedacted()
		if err != nil {
			t.Fatal(err)
		}
		meta := syncMeta{
			Version:   2,
			Hash:      datasetHash(data),
			UpdatedAt: time.Now().UTC().Format(time.RFC3339Nano),
		}
		done := make(chan struct{}, 1)
		saveSyncedDatasetThen(ws, data, meta, func() { done <- struct{}{} })
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("saveSyncedDatasetThen did not complete")
		}
		assertCleanBootAfterReplacement(t, fixture.row)
	})

	t.Run("preserves record outside verified chain", func(t *testing.T) {
		fixture := solp22Journal(t)
		ws := recordWorkspace()
		strayKey := recordWorkspacePrefix(ws) + "sync-stray-outside:0"
		strayVal := `{"table":"appkv","id":"sync:stray","after":"keep-me"}`
		solp22Batch(t, map[string]string{strayKey: strayVal}, nil)

		data, err := fixture.app.ExportJSONRedacted()
		if err != nil {
			t.Fatal(err)
		}
		meta := syncMeta{
			Version:   2,
			Hash:      datasetHash(data),
			UpdatedAt: time.Now().UTC().Format(time.RFC3339Nano),
		}
		done := make(chan struct{}, 1)
		saveSyncedDatasetThen(ws, data, meta, func() { done <- struct{}{} })
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("saveSyncedDatasetThen did not complete")
		}
		assertOnlyStrayRecordRemains(t, strayKey, strayVal)
	})
}

func TestSisterCallerSecureLockTransitionClearsVerifiedChain(t *testing.T) {
	isolateDurableGlobals(t)

	t.Run("clears verified chain", func(t *testing.T) {
		fixture := solp22Journal(t)
		config := applock.Config{}.WithPasscode("sister-lock-pass", "sister-lock-salt", 0, "")
		transition, err := prepareSecureLockTransition("sister-lock-pass", config, true)
		if err != nil {
			t.Fatalf("prepareSecureLockTransition: %v", err)
		}
		raw, _ := json.Marshal(transition)
		solp22Batch(t, map[string]string{secureLockTransitionKey: string(raw)}, nil)
		passcode, changed, err := recoverSecureLockTransition()
		if err != nil || !changed || passcode != "sister-lock-pass" {
			t.Fatalf("recoverSecureLockTransition = %q, %v, %v", passcode, changed, err)
		}
		assertCleanBootAfterReplacement(t, fixture.row)
	})

	t.Run("preserves record outside verified chain", func(t *testing.T) {
		solp22Journal(t)
		ws := recordWorkspace()
		strayKey := recordWorkspacePrefix(ws) + "lock-stray-outside:0"
		strayVal := `{"table":"appkv","id":"lock:stray","after":"keep-me"}`
		solp22Batch(t, map[string]string{strayKey: strayVal}, nil)

		config := applock.Config{}.WithPasscode("sister-lock-pass", "sister-lock-salt", 0, "")
		transition, err := prepareSecureLockTransition("sister-lock-pass", config, true)
		if err != nil {
			t.Fatalf("prepareSecureLockTransition: %v", err)
		}
		raw, _ := json.Marshal(transition)
		solp22Batch(t, map[string]string{secureLockTransitionKey: string(raw)}, nil)
		passcode, changed, err := recoverSecureLockTransition()
		if err != nil || !changed || passcode != "sister-lock-pass" {
			t.Fatalf("recoverSecureLockTransition = %q, %v, %v", passcode, changed, err)
		}
		assertOnlyStrayRecordRemains(t, strayKey, strayVal)
	})
}

func TestSisterCallerCommitThenReloadClearsVerifiedChain(t *testing.T) {
	isolateDurableGlobals(t)

	t.Run("clears verified chain", func(t *testing.T) {
		fixture := solp22Journal(t)
		reloads := onReload(t)
		restored, err := fixture.app.ExportJSONRedacted()
		if err != nil {
			t.Fatal(err)
		}
		commitThenReload(map[string]string{datasetStoreKey: string(restored)}, workspaceLeaveBehind, recordWorkspace())
		select {
		case <-reloads:
		case <-time.After(15 * time.Second):
			t.Fatal("commitThenReload did not reload")
		}
		fresh, err := appstate.New(io.Discard, false)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = fresh.Store().Close() })
		assertCleanBootAfterReplacement(t, fixture.row)
	})

	t.Run("switch preserves record outside verified chain for recovery on return", func(t *testing.T) {
		fixture := solp22Journal(t)
		withOtherWorkspace(t)
		reloads := onReload(t)
		ws := recordWorkspace()
		strayKey := recordWorkspacePrefix(ws) + "switch-stray-outside:0"
		strayVal := `{"table":"appkv","id":"switch:stray","after":"keep-me"}`
		solp22Batch(t, map[string]string{strayKey: strayVal}, nil)
		t.Cleanup(func() { solp22Batch(t, map[string]string{strayKey: ""}, nil) })

		switchWorkspace("other")
		select {
		case <-reloads:
		case <-time.After(15 * time.Second):
			t.Fatal("switchWorkspace did not reload")
		}
		browserstore.Barrier()
		if got := browserstore.GetString(strayKey); got != strayVal {
			t.Fatalf("stray record changed on switch away: got %q, want %q", got, strayVal)
		}
		if left := changeRecords(ws); len(left) != 1 || left[0] != strayKey {
			t.Fatalf("expected ONLY stray record in %s after switch away, got %v", ws, left)
		}

		// Switch back: untouched stray record must trigger recovery (repair=true).
		switchWorkspace(ws)
		select {
		case <-reloads:
		case <-time.After(15 * time.Second):
			t.Fatal("switchWorkspace back did not reload")
		}
		browserstore.Barrier()
		assertOnlyStrayRecordRemains(t, strayKey, strayVal)
		_ = fixture
	})
}

func TestSisterCallerApplyStartupWorkspacePreservesRecordOutsideChain(t *testing.T) {
	isolateDurableGlobals(t)
	fixture := solp22Journal(t)
	active := recordWorkspace()
	target := "startup-target"
	otherData, err := store.Export(store.EmptyDataset())
	if err != nil {
		t.Fatal(err)
	}
	bundle, _ := json.Marshal(map[string]string{datasetStoreKey: string(otherData)})
	reg := workspace.Registry{}.Add(active, "Active").Add(target, "Target").SetActive(active).SetStartup(target)
	regRaw, _ := json.Marshal(reg)
	strayKey := recordWorkspacePrefix(active) + "startup-stray-outside:0"
	strayVal := `{"table":"appkv","id":"startup:stray","after":"keep-me"}`
	solp22Batch(t, map[string]string{
		workspacesKey:     string(regRaw),
		wsBlobKey(target): string(bundle),
		strayKey:          strayVal,
	}, nil)
	t.Cleanup(func() {
		solp22Batch(t, map[string]string{
			wsBlobKey(active): "",
			wsBlobKey(target): "",
			strayKey:          "",
		}, nil)
	})

	applyStartupWorkspace()
	browserstore.Barrier()

	if got := browserstore.GetString(strayKey); got != strayVal {
		t.Fatalf("stray record outside verified chain was altered/cleared: got %q, want %q", got, strayVal)
	}
	if left := changeRecords(active); len(left) != 1 || left[0] != strayKey {
		t.Fatalf("expected ONLY stray key for %s to remain, got %v", active, left)
	}
	solp22AssertRow(t, loadBlob(active)[datasetStoreKey], fixture.row)
}
