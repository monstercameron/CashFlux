// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"context"
	"encoding/json"
	"strings"
	"syscall/js"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/atrest"
	"github.com/monstercameron/CashFlux/internal/browserstore"
)

func TestHydrateOpenedProtectedStorageRecoversDamagedDatasetFromBackup(t *testing.T) {
	fixture := jrnlFixture(t)
	oldRecovered := bootOpenedAfterProtectedError
	t.Cleanup(func() { bootOpenedAfterProtectedError = oldRecovered })

	initial := map[string]bool{}
	for _, key := range browserstore.Keys() {
		initial[key] = true
	}

	// Simulate passcode unlock completing after one encrypted dataset record was
	// damaged on disk while the checkpoint backup remains intact.
	solp22Batch(t, map[string]string{
		datasetCheckpointBackupKey: encodeCheckpointBackup(recordWorkspace(), fixture.checkpoint, ""),
	}, nil)
	const damaged = `{"format":"cashflux-atrest","version":1,"ciphertext":"broken`
	if err := enc31Wait(t, func(done func(error)) { browserstore.RemoveSecure(datasetStoreKey, done) }); err != nil {
		t.Fatal(err)
	}
	enc31RawRecord(t, datasetStoreKey, damaged)

	loaded := jrnlApp(t)
	appstate.Default = loaded
	bootOpenedAfterProtectedError = true
	hydrateOpenedProtectedStorage()

	if !hydrationSucceeded || !hadLocalDataset {
		t.Fatalf("hydrationSucceeded=%v hadLocalDataset=%v, want true/true (recovered from backup, not empty)", hydrationSucceeded, hadLocalDataset)
	}
	jrnlAssertRow(t, loaded, fixture.row.ID, fixture.row.Desc)

	retained := false
	for _, key := range browserstore.Keys() {
		if initial[key] || !strings.HasPrefix(key, journalRecoveryPrefix) {
			continue
		}
		raw, have, err := browserstore.GetSecure(key)
		if err != nil || !have {
			t.Fatal(err)
		}
		var copy recordRecovery
		if json.Unmarshal([]byte(raw), &copy) == nil && copy.ProtectedRecords[datasetStoreKey] == damaged {
			retained = true
		}
	}
	if !retained {
		t.Fatal("damaged dataset bytes were not retained in journal recovery copy")
	}
}

func TestSecondOpenWindowCannotOverwriteDamagedDatasetBeforeRecovery(t *testing.T) {
	fixture := jrnlFixture(t)
	// Window 2 hydrates normally and sets up its autosave writer before any
	// corruption hits IndexedDB.
	solp22Batch(t, map[string]string{
		datasetCheckpointBackupKey: encodeCheckpointBackup(recordWorkspace(), fixture.checkpoint, ""),
	}, nil)
	win2 := jrnlApp(t)
	appstate.Default = win2
	hydrateDataset()
	if !hydrationSucceeded || !hadLocalDataset {
		t.Fatalf("window 2 initial hydrate failed: succeeded=%v hadLocal=%v", hydrationSucceeded, hadLocalDataset)
	}
	saveNow, _ := newRecordAutosave(win2, browserstore.SetSecureBatch, func([]byte, time.Time) {})

	// Now cashflux:dataset becomes damaged on disk while Window 2 is still open.
	const damaged = `{"format":"cashflux-atrest","version":1,"ciphertext":"broken-while-win2-open`
	enc31RawRecord(t, datasetStoreKey, damaged)

	// Window 2 makes a local edit and attempts autosave, a gen-only workspace
	// commit, and a sign-in replacement commit (matching sync_v2_adapter /
	// cloud_commands). None may overwrite the damaged bytes on disk before
	// recovery stores them under a recovery key.
	if err := win2.SetSettingKV("cashflux:win2-probe", "1"); err != nil {
		t.Fatal(err)
	}
	saveNow()
	browserstore.Barrier()

	commitDone := make(chan error, 1)
	values, expected := prepareWorkspaceCommit(map[string]string{datasetStoreKey: fixture.checkpoint}, datasetMyGen)
	browserstore.SetSecureBatch(values, expected, func(err error) { commitDone <- err })
	if err := <-commitDone; err == nil {
		t.Fatal("window 2 gen-only workspace commit overwrote damaged dataset")
	}
	signInValues, signInExpected := prepareWorkspaceCommit(map[string]string{
		datasetStoreKey:            fixture.checkpoint,
		datasetHeadKey:             "",
		datasetCheckpointBackupKey: encodeCheckpointBackup(recordWorkspace(), fixture.checkpoint, `{"serverId":"https://sync.test","userId":"u1"}`),
		datasetOwnerKey:            `{"serverId":"https://sync.test","userId":"u1"}`,
	}, datasetMyGen)
	browserstore.SetSecureBatch(signInValues, signInExpected, func(err error) { commitDone <- err })
	if err := <-commitDone; err == nil {
		t.Fatal("sign-in commit overwrote damaged dataset before recovery kept its bytes")
	}

	snap, err := browserstore.ReadSecureSnapshotContext(context.Background(), []string{datasetStoreKey}, nil)
	if err != nil {
		t.Fatalf("ReadSecureSnapshot: %v", err)
	}
	if raw, ok := snap.EncodedRecord(datasetStoreKey); !ok || raw != damaged {
		t.Fatalf("damaged dataset bytes were altered by second open window: got %q", raw)
	}

	// Recovery on a fresh boot restores from the intact backup and retains the
	// exact damaged bytes in a journal-recovery copy.
	initial := map[string]bool{}
	for _, key := range browserstore.Keys() {
		initial[key] = true
	}
	win1 := jrnlApp(t)
	appstate.Default = win1
	hydrateDataset()
	if !hydrationSucceeded || !hadLocalDataset {
		t.Fatalf("window 1 recovery failed: succeeded=%v hadLocal=%v", hydrationSucceeded, hadLocalDataset)
	}
	jrnlAssertRow(t, win1, fixture.row.ID, fixture.row.Desc)
	retained := false
	for _, key := range browserstore.Keys() {
		if initial[key] || !strings.HasPrefix(key, journalRecoveryPrefix) {
			continue
		}
		raw, have, err := browserstore.GetSecure(key)
		if err != nil || !have {
			t.Fatal(err)
		}
		var copy recordRecovery
		if json.Unmarshal([]byte(raw), &copy) == nil && copy.ProtectedRecords[datasetStoreKey] == damaged {
			retained = true
		}
	}
	if !retained {
		t.Fatal("damaged dataset bytes were not retained during recovery")
	}
}

func TestDamagedDatasetBlocksAutosaveAndWorkspaceSwitchWithoutPanic(t *testing.T) {
	_ = jrnlFixture(t)
	// Remove the synthetic damaged record before jrnlFixture's LIFO cleanup
	// writes the original healthy fixture back via SetSecureBatch.
	t.Cleanup(func() {
		_ = enc31Wait(t, func(done func(error)) { browserstore.RemoveSecure(datasetStoreKey, done) })
	})
	const damaged = `{"format":"cashflux-atrest","version":1,"ciphertext":"broken-no-backup`
	if err := enc31Wait(t, func(done func(error)) { browserstore.RemoveSecure(datasetCheckpointBackupKey, done) }); err != nil {
		t.Fatal(err)
	}
	enc31RawRecord(t, datasetStoreKey, damaged)

	loaded := jrnlApp(t)
	appstate.Default = loaded
	hydrateDataset()
	if hydrationSucceeded {
		t.Fatal("hydrationSucceeded = true with damaged dataset and no backup")
	}

	// Starting autosave, attempting a save, and attempting a workspace bundle
	// must never panic or overwrite the damaged record.
	saveNow, _ := newRecordAutosave(loaded, browserstore.SetSecureBatch, func([]byte, time.Time) {})
	saveNow()
	browserstore.Barrier()
	_ = bundleCurrent()
	snap, err := browserstore.ReadSecureSnapshotContext(context.Background(), []string{datasetStoreKey}, nil)
	if err != nil {
		t.Fatalf("ReadSecureSnapshot: %v", err)
	}
	if raw, ok := snap.EncodedRecord(datasetStoreKey); !ok || raw != damaged {
		t.Fatalf("damaged dataset bytes were altered while quarantined: got %q", raw)
	}
}

func TestProtectedStorageGateShowsUpdateMessageOnNewerEnvelopeVersion(t *testing.T) {
	_ = jrnlFixture(t)
	enc31FakeDocument(t)
	showProtectedStorageGate(atrest.ErrUnsupportedEnvelopeVersion, func() {
		t.Fatal("onReady called for newer envelope version")
	})
	t.Cleanup(func() {
		if gate := js.Global().Get("document").Call("getElementById", appLockGateID); gate.Truthy() {
			gate.Call("remove")
		}
	})
	doc := js.Global().Get("document")
	msg := doc.Call("getElementById", "cf-applock-msg").Get("textContent").String()
	if !strings.Contains(strings.ToLower(msg), "newer version") || !strings.Contains(strings.ToLower(msg), "update") {
		t.Fatalf("gate message = %q, want newer-version update instruction", msg)
	}
	if !doc.Call("getElementById", "cf-protected-unlock").Get("disabled").Bool() {
		t.Fatal("unlock button should be disabled for newer envelope version")
	}
	if !doc.Call("getElementById", "cf-protected-recovery").Get("disabled").Bool() {
		t.Fatal("recovery button should be disabled for newer envelope version")
	}
}
