// SPDX-License-Identifier: MIT

package syncengine

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncstate"
)

// TestServerRollbackEntersConflictAndRecovers proves #752 at the syncengine level:
// When firstPage.Head < cursor.AppliedSeq (the server was restored from an older backup),
// SyncOnce never reports up-to-date, never silently replaces the server copy (even with
// PreserveConflict set), refuses newer-schema server snapshots with ErrNewerApp, and
// rewinds the cursor cleanly on resolution so subsequent syncs and merges succeed.
func TestServerRollbackEntersConflictAndRecovers(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 23, 19, 30, 0, 0, time.UTC)

	t.Run("snapshot rollback enters review-required conflict and ResolveMerge preserves synced and waiting edits", func(t *testing.T) {
		scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-rb-snap"}
		srv, cipher := newMemBlobSyncServer(), &fakeCipher{}
		local, state := newSQLiteLocalAdapter(t), newMemStateStore()
		seedHousehold(t, local.db)

		var autoCalled bool
		eng, err := New(Config{
			Scope:           scope,
			DeviceID:        "dev-a",
			Now:             func() time.Time { return now },
			HasLocalDataset: func() bool { return true },
			PreserveConflict: func(context.Context, StoredConflict, []byte) error {
				autoCalled = true
				return nil
			},
		}, srv, cipher, local, state)
		if err != nil {
			t.Fatal(err)
		}
		// Sync initial household -> seq 1 + snapshot at seq 1.
		if err := eng.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
		snap1 := srv.snapshots[scope.WorkspaceID]
		changes1 := append([]backendrpc.BlobChange(nil), srv.changes[scope.WorkspaceID]...)
		head1 := srv.head[scope.WorkspaceID]

		// Advance to seq 2 (acc-post-backup synced to server).
		chPost := captureDelta(t, local.db, func() {
			if err := local.db.PutAccount(domain.Account{
				ID: "acc-post-backup", Name: "After Backup", Class: domain.ClassAsset, Type: domain.TypeChecking,
				Currency: "USD", OpeningBalance: money.New(22000, "USD"),
			}); err != nil {
				t.Fatal(err)
			}
		})
		if err := eng.EnqueueRecords("chg-post", chPost); err != nil {
			t.Fatal(err)
		}
		if err := eng.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
		if eng.Status().AppliedSeq <= head1 {
			t.Fatalf("AppliedSeq = %d, want > %d", eng.Status().AppliedSeq, head1)
		}

		// Queue an offline waiting change (acc-waiting) while cursor is at seq 2.
		chWait := captureDelta(t, local.db, func() {
			if err := local.db.PutAccount(domain.Account{
				ID: "acc-waiting", Name: "Waiting Offline", Class: domain.ClassAsset, Type: domain.TypeChecking,
				Currency: "USD", OpeningBalance: money.New(33000, "USD"),
			}); err != nil {
				t.Fatal(err)
			}
		})
		if err := eng.EnqueueRecords("chg-wait", chWait); err != nil {
			t.Fatal(err)
		}

		// Restore server to backup at head1 (seq 1).
		srv.changes[scope.WorkspaceID] = changes1
		srv.head[scope.WorkspaceID] = head1
		srv.snapshots[scope.WorkspaceID] = snap1

		// SyncOnce must detect rollback, enter PhaseConflict with RequiresReview=true,
		// and NEVER auto-overwrite the server via PreserveConflict.
		if err := eng.SyncOnce(ctx); err != nil {
			t.Fatalf("SyncOnce after rollback: %v", err)
		}
		if eng.Status().Phase != syncstate.PhaseConflict {
			t.Fatalf("phase after server rollback = %q, want PhaseConflict", eng.Status().Phase)
		}
		if autoCalled {
			t.Fatal("PreserveConflict silently auto-resolved a server rollback conflict")
		}
		if srv.head[scope.WorkspaceID] != head1 {
			t.Fatalf("server head mutated to %d during rollback detection, want %d", srv.head[scope.WorkspaceID], head1)
		}
		conflict, err := state.LoadConflict(scope)
		if err != nil || conflict == nil || !conflict.RequiresReview || conflict.ServerHeadSeq != head1 {
			t.Fatalf("stored conflict = (%+v, %v), want RequiresReview=true ServerHeadSeq=%d", conflict, err, head1)
		}

		// A second SyncOnce before resolution must keep waiting (still no auto-overwrite).
		if err := eng.SyncOnce(ctx); err != nil {
			t.Fatalf("second SyncOnce before resolve: %v", err)
		}
		if autoCalled || eng.Status().Phase != syncstate.PhaseConflict {
			t.Fatalf("second SyncOnce bypassed review: autoCalled=%v phase=%q", autoCalled, eng.Status().Phase)
		}

		// ResolveMerge must keep BOTH acc-post-backup (lost on server) AND acc-waiting (waiting offline),
		// rewind cursor to head1, publish merged snapshot, and reach PhaseSynced.
		if _, err := eng.ResolveMerge(ctx, PreferLocal); err != nil {
			t.Fatalf("ResolveMerge: %v", err)
		}
		if eng.Status().Phase != syncstate.PhaseSynced {
			t.Fatalf("phase after ResolveMerge = %q, want PhaseSynced", eng.Status().Phase)
		}
		accounts, err := local.db.ListAccounts()
		if err != nil {
			t.Fatal(err)
		}
		byID := map[string]int64{}
		for _, a := range accounts {
			byID[a.ID] = a.OpeningBalance.Amount
		}
		if byID["acc-post-backup"] != 22000 || byID["acc-waiting"] != 33000 {
			t.Fatalf("merged accounts missing post-backup or waiting account: %v", byID)
		}
		if srv.head[scope.WorkspaceID] <= head1 {
			t.Fatalf("server head did not advance after ResolveMerge: %d <= %d", srv.head[scope.WorkspaceID], head1)
		}
	})

	t.Run("log-only rollback without snapshot and rollback to empty seq 0 both enter conflict", func(t *testing.T) {
		for _, toEmpty := range []bool{false, true} {
			name := "log-only"
			if toEmpty {
				name = "empty-seq-0"
			}
			t.Run(name, func(t *testing.T) {
				scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-rb-" + name}
				srv, cipher := newMemBlobSyncServer(), &fakeCipher{}
				local, state := newSQLiteLocalAdapter(t), newMemStateStore()
				seedHousehold(t, local.db)

				eng, err := New(Config{Scope: scope, DeviceID: "dev-a", Now: func() time.Time { return now }}, srv, cipher, local, state)
				if err != nil {
					t.Fatal(err)
				}
				if err := eng.SyncOnce(ctx); err != nil {
					t.Fatal(err)
				}
				changes1 := append([]backendrpc.BlobChange(nil), srv.changes[scope.WorkspaceID]...)
				head1 := srv.head[scope.WorkspaceID]

				ch2 := captureDelta(t, local.db, func() {
					if err := local.db.PutAccount(domain.Account{
						ID: "acc-2", Name: "Second", Class: domain.ClassAsset, Type: domain.TypeChecking,
						Currency: "USD", OpeningBalance: money.New(15000, "USD"),
					}); err != nil {
						t.Fatal(err)
					}
				})
				if err := eng.EnqueueRecords("chg-2", ch2); err != nil {
					t.Fatal(err)
				}
				if err := eng.SyncOnce(ctx); err != nil {
					t.Fatal(err)
				}

				delete(srv.snapshots, scope.WorkspaceID)
				if toEmpty {
					srv.changes[scope.WorkspaceID] = nil
					srv.head[scope.WorkspaceID] = 0
				} else {
					srv.changes[scope.WorkspaceID] = changes1
					srv.head[scope.WorkspaceID] = head1
				}

				if err := eng.SyncOnce(ctx); err != nil {
					t.Fatalf("SyncOnce(%s): %v", name, err)
				}
				if eng.Status().Phase != syncstate.PhaseConflict {
					t.Fatalf("phase(%s) = %q, want PhaseConflict", name, eng.Status().Phase)
				}
				if err := eng.ResolveKeepLocal(ctx); err != nil {
					t.Fatalf("ResolveKeepLocal(%s): %v", name, err)
				}
				if eng.Status().Phase != syncstate.PhaseSynced {
					t.Fatalf("phase after ResolveKeepLocal(%s) = %q, want PhaseSynced", name, eng.Status().Phase)
				}
			})
		}
	})

	t.Run("rollback to newer-schema server snapshot refuses with ErrNewerApp and saves no conflict", func(t *testing.T) {
		scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-rb-newer"}
		srv, cipher := newMemBlobSyncServer(), &fakeCipher{}
		local, state := newSQLiteLocalAdapter(t), newMemStateStore()
		seedHousehold(t, local.db)

		eng, err := New(Config{Scope: scope, DeviceID: "dev-a", Now: func() time.Time { return now }}, srv, cipher, local, state)
		if err != nil {
			t.Fatal(err)
		}
		if err := eng.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
		ch2 := captureDelta(t, local.db, func() {
			if err := local.db.PutAccount(domain.Account{
				ID: "acc-2", Name: "Second", Class: domain.ClassAsset, Type: domain.TypeChecking,
				Currency: "USD", OpeningBalance: money.New(15000, "USD"),
			}); err != nil {
				t.Fatal(err)
			}
		})
		if err := eng.EnqueueRecords("chg-2", ch2); err != nil {
			t.Fatal(err)
		}
		if err := eng.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}

		// Replace server state with an earlier head holding a newer-schema snapshot.
		baseJSON, err := local.ExportRedactedJSON()
		if err != nil {
			t.Fatal(err)
		}
		var doc map[string]any
		if err := json.Unmarshal(baseJSON, &doc); err != nil {
			t.Fatal(err)
		}
		doc["schemaVersion"] = store.SchemaVersion + 1
		newerJSON, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		encNewer, err := cipher.Encrypt(ctx, newerJSON)
		if err != nil {
			t.Fatal(err)
		}
		srv.changes[scope.WorkspaceID] = srv.changes[scope.WorkspaceID][:1]
		srv.head[scope.WorkspaceID] = 1
		srv.snapshots[scope.WorkspaceID] = backendrpc.GetSnapshotResponse{Found: true, CoversSeq: 1, Blob: encNewer}

		if err := eng.SyncOnce(ctx); !errors.Is(err, ErrNewerApp) {
			t.Fatalf("SyncOnce rollback to newer schema = %v, want ErrNewerApp", err)
		}
		if eng.Status().Phase != syncstate.PhaseNewerApp {
			t.Fatalf("phase = %q, want PhaseNewerApp", eng.Status().Phase)
		}
		if c, _ := state.LoadConflict(scope); c != nil {
			t.Fatalf("unexpected conflict saved for newer-schema rollback: %+v", c.Checkpoint.ID)
		}
	})
}
