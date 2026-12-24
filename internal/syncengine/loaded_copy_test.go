// SPDX-License-Identifier: MIT

package syncengine

import (
	"context"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/syncstate"
)

type newerSnapTransport struct {
	*memBlobSyncServer
	onFirstGetSnap func()
	fired          bool
}

func (t *newerSnapTransport) GetSnapshot(ctx context.Context, req backendrpc.GetSnapshotRequest) (backendrpc.GetSnapshotResponse, error) {
	if !t.fired && t.onFirstGetSnap != nil {
		t.fired = true
		t.onFirstGetSnap()
	}
	return t.memBlobSyncServer.GetSnapshot(ctx, req)
}

// When a snapshot uploaded between ListChanges and GetSnapshot covers a newer
// sequence than the change-log head returned on the first page, a clean device
// (both fresh and catching up across a pruned log) adopts it without raising
// an extra conflict prompt.
func TestLoadedCopyNewerThanChangeLogNoExtraConflict(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)

	for _, tc := range []struct {
		name      string
		truncated bool
	}{
		{"fresh bootstrap", false},
		{"pruned log catch-up", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-newer-copy"}
			srv, cipher := newMemBlobSyncServer(), &fakeCipher{}

			localA := newSQLiteLocalAdapter(t)
			seedHousehold(t, localA.db)
			engA, err := New(Config{Scope: scope, DeviceID: "dev-a", SnapshotInterval: 1000, Now: func() time.Time { return now }}, srv, cipher, localA, newMemStateStore())
			if err != nil {
				t.Fatal(err)
			}
			if err := engA.SyncOnce(ctx); err != nil {
				t.Fatal(err)
			}

			localB, stateB := newSQLiteLocalAdapter(t), newMemStateStore()
			tr := &newerSnapTransport{memBlobSyncServer: srv}
			engB, err := New(Config{Scope: scope, DeviceID: "dev-b", SnapshotInterval: 1000, Now: func() time.Time { return now }}, tr, cipher, localB, stateB)
			if err != nil {
				t.Fatal(err)
			}

			if tc.truncated {
				// Bring B to seq 1, then advance A to seq 2 and prune up to seq 2 so B hits truncation.
				if err := engB.SyncOnce(ctx); err != nil {
					t.Fatal(err)
				}
				buy(t, localA, engA, "tx-2")
				if err := engA.SyncOnce(ctx); err != nil {
					t.Fatal(err)
				}
				raw2, err := localA.ExportRedactedJSON()
				if err != nil {
					t.Fatal(err)
				}
				if out, err := srv.PutSnapshot(ctx, backendrpc.PutSnapshotRequest{Workspace: scope.WorkspaceID, CoversSeq: srv.head[scope.WorkspaceID], Blob: sealed(t, raw2)}); err != nil || !out.Accepted {
					t.Fatalf("PutSnapshot(2): %+v %v", out, err)
				}
				srv.pruneBefore(scope.WorkspaceID, srv.head[scope.WorkspaceID])
			}

			// Between B's first ListChanges and GetSnapshot, A pushes another change and uploads a
			// snapshot whose CoversSeq is strictly newer than the head B saw in ListChanges.
			tr.onFirstGetSnap = func() {
				buy(t, localA, engA, "tx-newer")
				if err := engA.SyncOnce(ctx); err != nil {
					t.Errorf("engA push newer: %v", err)
					return
				}
				raw, err := localA.ExportRedactedJSON()
				if err != nil {
					t.Errorf("export newer: %v", err)
					return
				}
				if out, err := srv.PutSnapshot(ctx, backendrpc.PutSnapshotRequest{Workspace: scope.WorkspaceID, CoversSeq: srv.head[scope.WorkspaceID], Blob: sealed(t, raw)}); err != nil || !out.Accepted {
					t.Errorf("PutSnapshot(newer): %+v %v", out, err)
				}
			}

			if err := engB.SyncOnce(ctx); err != nil {
				t.Fatalf("engB SyncOnce: %v", err)
			}
			if engB.Status().Phase != syncstate.PhaseSynced {
				t.Fatalf("phase = %q (%s), want PhaseSynced", engB.Status().Phase, engB.Status().Message)
			}
			if c, _ := stateB.LoadConflict(scope); c != nil {
				t.Fatalf("unexpected conflict prompt: %+v", c.Checkpoint.ID)
			}
			checkBought(t, localB, "tx-newer")
			if tc.truncated {
				checkBought(t, localB, "tx-2")
			}
			if cur, _ := stateB.LoadCursor(scope); cur.AppliedSeq != srv.head[scope.WorkspaceID] {
				t.Fatalf("AppliedSeq = %d, want %d", cur.AppliedSeq, srv.head[scope.WorkspaceID])
			}
		})
	}
}
