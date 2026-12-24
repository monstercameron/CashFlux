// SPDX-License-Identifier: MIT

package syncengine

import (
	"context"
	"testing"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
)

// busyServer lets another device in just before it takes the changes of this one.
type busyServer struct {
	*memBlobSyncServer
	between func()
}

func (s *busyServer) AppendChanges(ctx context.Context, req backendrpc.AppendChangesRequest) (backendrpc.AppendChangesResponse, error) {
	if between := s.between; between != nil {
		s.between = nil
		between()
	}
	return s.memBlobSyncServer.AppendChanges(ctx, req)
}

// A change that another device sends between this device's look at the log and its own sending has
// the smaller number. It is still fetched, and it is in no snapshot that says it holds it.
func TestAChangeThatCameInBetweenIsNotSkipped(t *testing.T) {
	ctx := context.Background()
	scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-1"}
	mem := newMemBlobSyncServer()
	localA, localB := newSQLiteLocalAdapter(t), newSQLiteLocalAdapter(t)
	seedHousehold(t, localA.db)
	a, err := New(Config{Scope: scope, DeviceID: "dev-a", SnapshotInterval: 1000}, mem, &fakeCipher{}, localA, newMemStateStore())
	if err != nil {
		t.Fatal(err)
	}
	server, state := &busyServer{memBlobSyncServer: mem}, newMemStateStore()
	b, err := New(Config{Scope: scope, DeviceID: "dev-b", SnapshotInterval: 1}, server, &fakeCipher{}, localB, state)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range []*Engine{a, b} {
		if err := e.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
	}

	buy(t, localA, a, "from-a")
	buy(t, localB, b, "from-b")
	server.between = func() {
		if err := a.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.RequestSync(ctx); err != nil {
		t.Fatal(err)
	}
	checkBought(t, localB, "from-a", "from-b")
	if cursor, _ := state.LoadCursor(scope); cursor.AppliedSeq != 3 {
		t.Errorf("applied up to %d, want 3", cursor.AppliedSeq)
	}

	// Somebody new starts from the snapshot of the second device.
	mem.pruneBefore("ws-1", mem.snapshots["ws-1"].CoversSeq)
	localC := newSQLiteLocalAdapter(t)
	c, err := New(Config{Scope: scope, DeviceID: "dev-c"}, mem, &fakeCipher{}, localC, newMemStateStore())
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	checkBought(t, localC, "from-a", "from-b")
}
