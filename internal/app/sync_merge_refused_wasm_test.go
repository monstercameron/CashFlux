// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/syncengine"
)

type mergeCheckTransport struct {
	appends   int
	snapshots int
}

func (m *mergeCheckTransport) AppendChanges(_ context.Context, _ backendrpc.AppendChangesRequest) (backendrpc.AppendChangesResponse, error) {
	m.appends++
	return backendrpc.AppendChangesResponse{}, nil
}

func (m *mergeCheckTransport) ListChanges(_ context.Context, _ backendrpc.ListChangesRequest) (backendrpc.ListChangesResponse, error) {
	return backendrpc.ListChangesResponse{}, nil
}

func (m *mergeCheckTransport) PutSnapshot(_ context.Context, _ backendrpc.PutSnapshotRequest) (backendrpc.PutSnapshotResponse, error) {
	m.snapshots++
	return backendrpc.PutSnapshotResponse{}, nil
}

func (m *mergeCheckTransport) GetSnapshot(_ context.Context, _ backendrpc.GetSnapshotRequest) (backendrpc.GetSnapshotResponse, error) {
	return backendrpc.GetSnapshotResponse{}, nil
}

type mergeCheckCipher struct{}

func (mergeCheckCipher) Ready() error { return nil }
func (mergeCheckCipher) Encrypt(_ context.Context, plain []byte) ([]byte, error) {
	return append([]byte(nil), plain...), nil
}
func (mergeCheckCipher) Decrypt(_ context.Context, ciphertext []byte) ([]byte, error) {
	return append([]byte(nil), ciphertext...), nil
}

// TestV2SaveConflictCompactsLocalJSONAndRefusesResolveMerge checks whether
// ResolveMerge can succeed on main when using the real v2BrowserStateStore
// and real ExportRedactedJSON output with zero local edits in between.
func TestV2SaveConflictCompactsLocalJSONAndRefusesResolveMerge(t *testing.T) {
	fixpullFixture(t)
	if err := appstate.Init(nil, false); err != nil {
		t.Fatalf("appstate.Init: %v", err)
	}
	app := appstate.Default
	t.Cleanup(func() { _ = app.Store().Close() })

	datasetMyGen = readDatasetGen()
	if err := app.PutAccount(domain.Account{
		ID:             "acct-merge-1",
		Name:           "Checking",
		Currency:       "USD",
		Class:          domain.ClassAsset,
		Type:           domain.TypeChecking,
		OpeningBalance: money.New(100000, "USD"),
		OwnerID:        domain.GroupOwnerID,
		Scope:          domain.ScopeShared,
	}); err != nil {
		t.Fatalf("PutAccount: %v", err)
	}
	if err := app.PutTransaction(domain.Transaction{
		ID:        "tx-merge-1",
		AccountID: "acct-merge-1",
		Payee:     "Local Coffee",
		Desc:      "Local Coffee",
		Date:      time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC),
		Amount:    money.New(-450, "USD"),
	}); err != nil {
		t.Fatalf("PutTransaction: %v", err)
	}

	scope := conflictcheckpoint.Scope{
		ServerID:    "https://sync.example.test",
		AccountID:   "acct-user-1",
		WorkspaceID: "ws-merge-check",
	}
	oldWrite, oldRemove := v2SecureWrite, v2SecureRemove
	t.Cleanup(func() {
		v2SecureWrite, v2SecureRemove = oldWrite, oldRemove
		browserstore.SetMemory(v2ScopeKey(v2ConflictKeyPrefix, scope), "")
		browserstore.SetMemory(v2ScopeKey(v2CursorKeyPrefix, scope), "")
		browserstore.SetMemory(v2OutboxStoreKey, "")
	})
	v2SecureWrite = func(key, value string, done func(error)) {
		browserstore.SetMemory(key, value)
		done(nil)
	}
	v2SecureRemove = func(key string, done func(error)) {
		browserstore.SetMemory(key, "")
		done(nil)
	}

	local := v2LocalDatasetAdapter{scope: scope}
	stateStore := v2BrowserStateStore{}

	revBefore := app.Rev()
	exported, err := local.ExportRedactedJSON()
	if err != nil {
		t.Fatalf("ExportRedactedJSON: %v", err)
	}
	if !bytes.Contains(exported, []byte("\n  ")) {
		t.Fatalf("expected real ExportRedactedJSON to be indented JSON, got len=%d", len(exported))
	}
	serverCopy := bytes.ReplaceAll(exported, []byte("Local Coffee"), []byte("Server Coffee"))

	stored := syncengine.StoredConflict{
		Checkpoint: conflictcheckpoint.Checkpoint{
			ID:              "cp-merge-check",
			Scope:           scope,
			CreatedAt:       conflictcheckpoint.RevisionOrder{DatasetRevision: revBefore, DeviceCounter: 1},
			CreatedWallTime: time.Date(2026, 12, 23, 17, 0, 0, 0, time.UTC),
			Origin:          conflictcheckpoint.OriginRejectedPush,
			BaseVersion:     1,
			DeviceLabel:     "This browser",
			State:           conflictcheckpoint.StateKept,
		},
		LocalJSON:     json.RawMessage(append([]byte(nil), exported...)),
		ServerJSON:    json.RawMessage(append([]byte(nil), serverCopy...)),
		ServerHeadSeq: 2,
	}
	if err := stateStore.SaveConflict(stored); err != nil {
		t.Fatalf("SaveConflict: %v", err)
	}

	loaded, err := stateStore.LoadConflict(scope)
	if err != nil {
		t.Fatalf("LoadConflict: %v", err)
	}
	if loaded == nil {
		t.Fatal("LoadConflict returned nil after SaveConflict")
	}

	current, err := local.ExportRedactedJSON()
	if err != nil {
		t.Fatalf("second ExportRedactedJSON: %v", err)
	}
	if app.Rev() != revBefore {
		t.Fatalf("app revision changed unexpectedly: before=%d after=%d", revBefore, app.Rev())
	}
	if !bytes.Equal(current, exported) {
		t.Fatalf("current export bytes drifted without edits: len(before)=%d len(after)=%d", len(exported), len(current))
	}

	currentHash := syncengine.HashBytes(current)
	loadedHash := syncengine.HashBytes(loaded.LocalJSON)
	t.Logf("exported indented=%v len=%d hash=%s", bytes.Contains(current, []byte("\n  ")), len(current), currentHash)
	t.Logf("loaded   indented=%v len=%d hash=%s", bytes.Contains(loaded.LocalJSON, []byte("\n  ")), len(loaded.LocalJSON), loadedHash)

	if currentHash == loadedHash {
		t.Fatalf("unexpectedly matched hashes after SaveConflict/LoadConflict: %s", currentHash)
	}

	transport := &mergeCheckTransport{}
	eng, err := syncengine.New(syncengine.Config{
		Scope:         scope,
		DeviceID:      "dev-merge-check",
		DeviceLabel:   "This browser",
		NewID:         func() string { return "chg-merge-check" },
		LocalRevision: func() uint64 { return app.Rev() },
	}, transport, mergeCheckCipher{}, local, stateStore)
	if err != nil {
		t.Fatalf("syncengine.New: %v", err)
	}

	for _, prefer := range []syncengine.MergePreference{syncengine.PreferLocal, syncengine.PreferServer} {
		_, err := eng.ResolveMerge(context.Background(), prefer)
		t.Logf("ResolveMerge(%q) err = %v", prefer, err)
		if !errors.Is(err, syncengine.ErrConflictCopyOutdated) {
			t.Fatalf("ResolveMerge(%q) = %v, want ErrConflictCopyOutdated", prefer, err)
		}
		stillThere, loadErr := stateStore.LoadConflict(scope)
		if loadErr != nil || stillThere == nil {
			t.Fatalf("after refused ResolveMerge(%q), conflict state = (%v, %v), want conflict still kept", prefer, stillThere != nil, loadErr)
		}
	}
}
