// SPDX-License-Identifier: MIT

package syncengine

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncstate"
)

// A household on a newer version of the app sends records this version does not know in full. This
// device takes none of them, says why, and keeps its own unsent change until it is updated (#774).
func TestAChangeFromANewerAppWaitsForTheUpdate(t *testing.T) {
	// The versions go by the saved household, not by BatchFormatVersion, so that a new version of the
	// household without one for the batches fails here.
	const own, next = store.SchemaVersion - 1, store.SchemaVersion
	ctx := context.Background()
	scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-default"}
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	for version, taken := range map[int]bool{own: true, next: false} {
		t.Run(fmt.Sprint(version), func(t *testing.T) {
			srv, cipher := newMemBlobSyncServer(), &fakeCipher{}
			local, state := newSQLiteLocalAdapter(t), newMemStateStore()
			seedHousehold(t, local.db)
			eng, err := New(Config{Scope: scope, DeviceID: "dev-b", Now: func() time.Time { return now }}, srv, cipher, local, state)
			if err != nil {
				t.Fatal(err)
			}
			if err := eng.SyncOnce(ctx); err != nil {
				t.Fatal(err)
			}
			before := eng.Status().AppliedSeq

			// The other device renames the account and saves something new with it.
			accounts, err := local.db.ListAccounts()
			if err != nil {
				t.Fatal(err)
			}
			renamed := accounts[0]
			renamed.Name = "Everyday"
			raw, err := json.Marshal(renamed)
			if err != nil {
				t.Fatal(err)
			}
			raw = append(raw[:len(raw)-1], `,"fromANewerApp":true}`...)
			batch, err := json.Marshal(ChangeBatch{Version: version, ChangeID: "chg-a", WorkspaceID: scope.WorkspaceID, DeviceID: "dev-a",
				Kind: BatchKindRecords, Changes: []store.RecordChange{{Table: "accounts", ID: renamed.ID, After: raw}}, CreatedAt: now})
			if err != nil {
				t.Fatal(err)
			}
			blob, err := cipher.Encrypt(ctx, batch)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := srv.AppendChanges(ctx, backendrpc.AppendChangesRequest{Workspace: scope.WorkspaceID,
				Changes: []backendrpc.BlobChange{{ChangeID: "chg-a", Blob: blob}}}); err != nil {
				t.Fatal(err)
			}

			change := captureDelta(t, local.db, func() {
				if err := local.db.PutTransaction(domain.Transaction{ID: "tx-b", AccountID: "acc-1", CategoryID: "cat-1",
					Date: now, Amount: money.New(-3200, "USD"), Payee: "Books", Desc: "Books"}); err != nil {
					t.Fatal(err)
				}
			})
			if err := eng.EnqueueRecords("chg-b", change); err != nil {
				t.Fatal(err)
			}

			// Twice: the second try must not step over what the first one refused.
			for range 2 {
				err = eng.SyncOnce(ctx)
				if (err == nil) != taken {
					t.Fatalf("taken = %v, and the sync said: %v", taken, err)
				}
			}
			accounts, err = local.db.ListAccounts()
			if err != nil {
				t.Fatal(err)
			}
			waiting, err := state.LoadOutbox()
			if err != nil {
				t.Fatal(err)
			}
			transactions, err := local.db.ListTransactions()
			if err != nil {
				t.Fatal(err)
			}
			if len(transactions) != 2 {
				t.Errorf("this device has %d entries, want its 2", len(transactions))
			}
			sent := len(srv.changes[scope.WorkspaceID])
			if taken {
				if accounts[0].Name != "Everyday" || len(waiting) != 0 || sent != 3 {
					t.Errorf("account %q, %d changes waiting, %d on the server", accounts[0].Name, len(waiting), sent)
				}
				return
			}
			if got := eng.Status(); got.Phase != syncstate.PhaseError || got.Message != ErrNewerApp.Error() {
				t.Errorf("a person reads %q in the state %q", got.Message, got.Phase)
			}
			if accounts[0].Name != "Checking" {
				t.Errorf("the account became %q", accounts[0].Name)
			}
			if len(waiting) != 1 || waiting[0].ChangeID != "chg-b" || sent != 2 {
				t.Errorf("waiting %+v, %d on the server: the own change has to wait here", waiting, sent)
			}
			if at := eng.Status().AppliedSeq; at != before {
				t.Errorf("read up to %d, was %d: the refused change would never be read again", at, before)
			}
		})
	}
}
