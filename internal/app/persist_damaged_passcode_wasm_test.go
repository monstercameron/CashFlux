// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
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
	enc31RawRecord(t, datasetStoreKey, damaged)

	// Remove the cached entry cleanly, then place damaged ciphertext directly in
	// IndexedDB so browserstore.GetString returns "" (matching a post-unlock cache
	// with an isolated read error) while GetSecure reports the record error.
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
