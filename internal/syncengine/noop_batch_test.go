// SPDX-License-Identifier: MIT

package syncengine

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncstate"
)

// TestNoOpRecordBatchReadTolerantlyWriteStrict proves #877:
//   - Writing stays strict: ChangeBatch.Encode refuses a record batch whose changes
//     are net no-ops (Before == nil && After == nil, Before == After, or cancelling edits).
//   - Reading stays tolerant: DecodeChangeBatch accepts such a batch, SyncOnce applies it
//     as nothing (never deleting existing records or failing on unknown tables), and
//     cursor.AppliedSeq advances cleanly past it.
func TestNoOpRecordBatchReadTolerantlyWriteStrict(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 23, 19, 30, 0, 0, time.UTC)
	scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-noop"}

	srv, cipher := newMemBlobSyncServer(), &fakeCipher{}
	local, state := newSQLiteLocalAdapter(t), newMemStateStore()
	seedHousehold(t, local.db)

	accounts, err := local.db.ListAccounts()
	if err != nil || len(accounts) == 0 {
		t.Fatalf("ListAccounts: (%+v, %v)", accounts, err)
	}
	origAcc := accounts[0]
	origJSON, err := json.Marshal(origAcc)
	if err != nil {
		t.Fatal(err)
	}
	tempAcc := origAcc
	tempAcc.Name = "Temporary Rename"
	tempJSON, err := json.Marshal(tempAcc)
	if err != nil {
		t.Fatal(err)
	}

	noopCases := []struct {
		name    string
		id      string
		changes []store.RecordChange
	}{
		{
			name: "nil before and after on existing record",
			id:   "noop-nil",
			changes: []store.RecordChange{
				{Table: "accounts", ID: origAcc.ID},
			},
		},
		{
			name: "identical before and after",
			id:   "noop-same",
			changes: []store.RecordChange{
				{Table: "accounts", ID: origAcc.ID, Before: origJSON, After: origJSON},
			},
		},
		{
			name: "cancelling edits",
			id:   "noop-cancel",
			changes: []store.RecordChange{
				{Table: "accounts", ID: origAcc.ID, Before: origJSON, After: tempJSON},
				{Table: "accounts", ID: origAcc.ID, Before: tempJSON, After: origJSON},
			},
		},
		{
			name: "unknown table with nil before and after",
			id:   "noop-unknown",
			changes: []store.RecordChange{
				{Table: "future_table", ID: "f-1"},
			},
		},
	}

	// 1. Writing stays strict: Encode rejects every net no-op batch.
	// 2. Reading stays tolerant: DecodeChangeBatch + Validate accept the wire JSON.
	for _, tc := range noopCases {
		batch := ChangeBatch{
			Version:     BatchFormatVersion,
			ChangeID:    tc.id,
			WorkspaceID: scope.WorkspaceID,
			DeviceID:    "dev-remote",
			Kind:        BatchKindRecords,
			Changes:     tc.changes,
			CreatedAt:   now,
		}
		if _, err := batch.Encode(); err == nil {
			t.Fatalf("%s: ChangeBatch.Encode succeeded on net no-op batch, want error", tc.name)
		}
		raw, err := json.Marshal(batch)
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := DecodeChangeBatch(raw)
		if err != nil {
			t.Fatalf("%s: DecodeChangeBatch rejected no-op batch: %v", tc.name, err)
		}
		if err := decoded.Validate(); err != nil {
			t.Fatalf("%s: Validate rejected decoded no-op batch: %v", tc.name, err)
		}
	}

	// 3. End-to-end SyncOnce: push initial household, then append all no-op batches from another device,
	// plus a real follow-up change after them. SyncOnce must apply the no-op batches as nothing
	// (leaving origAcc intact), move AppliedSeq past all of them, and apply the follow-up change.
	eng, err := New(Config{Scope: scope, DeviceID: "dev-local", Now: func() time.Time { return now }}, srv, cipher, local, state)
	if err != nil {
		t.Fatal(err)
	}
	if err := eng.SyncOnce(ctx); err != nil {
		t.Fatalf("initial SyncOnce: %v", err)
	}
	beforeSeq := eng.Status().AppliedSeq

	for _, tc := range noopCases {
		raw, err := json.Marshal(ChangeBatch{
			Version:     BatchFormatVersion,
			ChangeID:    tc.id,
			WorkspaceID: scope.WorkspaceID,
			DeviceID:    "dev-remote",
			BaseSeq:     beforeSeq,
			Kind:        BatchKindRecords,
			Changes:     tc.changes,
			CreatedAt:   now,
		})
		if err != nil {
			t.Fatal(err)
		}
		blob, err := cipher.Encrypt(ctx, raw)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := srv.AppendChanges(ctx, backendrpc.AppendChangesRequest{
			Workspace: scope.WorkspaceID,
			Changes:   []backendrpc.BlobChange{{ChangeID: tc.id, DeviceID: "dev-remote", Blob: blob}},
		}); err != nil {
			t.Fatal(err)
		}
	}

	// Sync across all four no-op batches: must succeed, keep origAcc untouched, and advance AppliedSeq.
	if err := eng.SyncOnce(ctx); err != nil {
		t.Fatalf("SyncOnce across no-op batches: %v", err)
	}
	if eng.Status().Phase != syncstate.PhaseSynced {
		t.Fatalf("phase = %q, want PhaseSynced", eng.Status().Phase)
	}
	wantSeq := beforeSeq + int64(len(noopCases))
	if got := eng.Status().AppliedSeq; got != wantSeq {
		t.Fatalf("AppliedSeq = %d, want %d (cursor did not advance across no-op batches)", got, wantSeq)
	}

	afterAccounts, err := local.db.ListAccounts()
	if err != nil {
		t.Fatal(err)
	}
	var sawOrig bool
	for _, a := range afterAccounts {
		if a.ID == origAcc.ID {
			sawOrig = true
			if a.Name != origAcc.Name || a.OpeningBalance != origAcc.OpeningBalance {
				t.Fatalf("origAcc mutated by no-op batch: got %+v, want %+v", a, origAcc)
			}
		}
	}
	if !sawOrig {
		t.Fatalf("origAcc %q was deleted by no-op batch (Before==nil && After==nil)", origAcc.ID)
	}

	// Also verify a subsequent real change from the remote device still applies cleanly.
	afterAcc := domain.Account{
		ID: "acc-after-noop", Name: "After NoOp", Class: domain.ClassAsset, Type: domain.TypeChecking,
		Currency: "USD", OpeningBalance: money.New(55500, "USD"),
	}
	afterRaw, err := json.Marshal(afterAcc)
	if err != nil {
		t.Fatal(err)
	}
	realRaw, err := (ChangeBatch{
		Version:     BatchFormatVersion,
		ChangeID:    "real-after-noop",
		WorkspaceID: scope.WorkspaceID,
		DeviceID:    "dev-remote",
		BaseSeq:     wantSeq,
		Kind:        BatchKindRecords,
		Changes:     []store.RecordChange{{Table: "accounts", ID: afterAcc.ID, After: afterRaw}},
		CreatedAt:   now,
	}).Encode()
	if err != nil {
		t.Fatal(err)
	}
	realBlob, err := cipher.Encrypt(ctx, realRaw)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := srv.AppendChanges(ctx, backendrpc.AppendChangesRequest{
		Workspace: scope.WorkspaceID,
		Changes:   []backendrpc.BlobChange{{ChangeID: "real-after-noop", DeviceID: "dev-remote", Blob: realBlob}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := eng.SyncOnce(ctx); err != nil {
		t.Fatalf("SyncOnce after real change: %v", err)
	}
	if eng.Status().AppliedSeq != wantSeq+1 {
		t.Fatalf("AppliedSeq after real change = %d, want %d", eng.Status().AppliedSeq, wantSeq+1)
	}
	finalAccounts, err := local.db.ListAccounts()
	if err != nil {
		t.Fatal(err)
	}
	var sawAfter bool
	for _, a := range finalAccounts {
		if a.ID == afterAcc.ID && a.OpeningBalance.Amount == 55500 {
			sawAfter = true
		}
	}
	if !sawAfter {
		t.Fatalf("follow-up real account missing after no-op batches: %+v", finalAccounts)
	}
}
