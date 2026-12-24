// SPDX-License-Identifier: MIT

package syncengine

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/syncstate"
)

// pagedServer changes the pages of a server on their way to a device, and counts them.
type pagedServer struct {
	*memBlobSyncServer
	asked int
	page  pageFunc
}

type pageFunc = func(asked int, req backendrpc.ListChangesRequest) (backendrpc.ListChangesResponse, error)

func (s *pagedServer) ListChanges(ctx context.Context, req backendrpc.ListChangesRequest) (backendrpc.ListChangesResponse, error) {
	s.asked++
	if s.asked > 50 {
		return backendrpc.ListChangesResponse{}, errors.New("asked without end")
	}
	if s.page != nil {
		return s.page(s.asked, req)
	}
	return s.memBlobSyncServer.ListChanges(ctx, req)
}

func buy(t *testing.T, local *sqliteLocalAdapter, e *Engine, id string) {
	t.Helper()
	delta := captureDelta(t, local.db, func() {
		if err := local.db.PutTransaction(domain.Transaction{
			ID: id, AccountID: "acc-1", CategoryID: "cat-1",
			Date: time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC), Amount: money.New(-100, "USD"), Payee: id, Desc: id,
		}); err != nil {
			t.Fatal(err)
		}
	})
	if err := e.EnqueueRecords("change-"+id, delta); err != nil {
		t.Fatal(err)
	}
}

func checkBought(t *testing.T, local *sqliteLocalAdapter, ids ...string) {
	t.Helper()
	for _, id := range ids {
		if _, ok, err := local.db.GetTransaction(id); err != nil || !ok {
			t.Errorf("%s is missing (%v)", id, err)
		}
	}
}

// followers makes a server with the changes of one device, and a second device that knows only the
// first of them and asks for two at a time through the returned server.
func followers(t *testing.T) (*pagedServer, *Engine, *sqliteLocalAdapter, *memStateStore, conflictcheckpoint.Scope) {
	t.Helper()
	ctx := context.Background()
	scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-1"}
	mem := newMemBlobSyncServer()
	localA := newSQLiteLocalAdapter(t)
	seedHousehold(t, localA.db)
	first, err := New(Config{Scope: scope, DeviceID: "dev-a", SnapshotInterval: 1000}, mem, &fakeCipher{}, localA, newMemStateStore())
	if err != nil {
		t.Fatal(err)
	}
	if err := first.SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	server := &pagedServer{memBlobSyncServer: mem}
	localB, stateB := newSQLiteLocalAdapter(t), newMemStateStore()
	second, err := New(Config{Scope: scope, DeviceID: "dev-b", PageLimit: 2, SnapshotInterval: 1000}, server, &fakeCipher{}, localB, stateB)
	if err != nil {
		t.Fatal(err)
	}
	if err := second.SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	for n := range 6 {
		buy(t, localA, first, fmt.Sprintf("tx-%d", n))
		if err := first.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
	}
	server.asked = 0
	return server, second, localB, stateB, scope
}

var bought = []string{"tx-0", "tx-1", "tx-2", "tx-3", "tx-4", "tx-5"}

func TestChangesComeInSeveralPages(t *testing.T) {
	server, e, local, state, scope := followers(t)
	if err := e.SyncOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	checkBought(t, local, bought...)
	if cursor, _ := state.LoadCursor(scope); cursor.AppliedSeq != 7 || server.asked != 3 {
		t.Errorf("applied %d with %d questions, want 7 with 3", cursor.AppliedSeq, server.asked)
	}
}

// A server that repeats, skips or loses changes does not hold the sync, and what it sent is not
// taken for everything there is.
func TestChangesOutOfOrderChangeNothing(t *testing.T) {
	list := func(s *pagedServer, since int64, limit int) (backendrpc.ListChangesResponse, error) {
		return s.memBlobSyncServer.ListChanges(context.Background(), backendrpc.ListChangesRequest{Workspace: "ws-1", Since: since, Limit: limit})
	}
	servers := []struct {
		name  string
		pages func(s *pagedServer) pageFunc
	}{
		{"it ignores what was asked for", func(s *pagedServer) pageFunc {
			return func(_ int, req backendrpc.ListChangesRequest) (backendrpc.ListChangesResponse, error) {
				return list(s, 1, req.Limit)
			}
		}},
		{"pages overlap", func(s *pagedServer) pageFunc {
			return func(asked int, req backendrpc.ListChangesRequest) (backendrpc.ListChangesResponse, error) {
				if asked > 1 {
					req.Since--
				}
				return list(s, req.Since, req.Limit)
			}
		}},
		{"the first page begins too early", func(s *pagedServer) pageFunc {
			return func(_ int, req backendrpc.ListChangesRequest) (backendrpc.ListChangesResponse, error) {
				return list(s, max(req.Since-1, 0), 100)
			}
		}},
		{"a change is left out", func(s *pagedServer) pageFunc {
			return func(asked int, req backendrpc.ListChangesRequest) (backendrpc.ListChangesResponse, error) {
				if asked > 1 {
					req.Since++
				}
				return list(s, req.Since, req.Limit)
			}
		}},
		{"a page goes back", func(s *pagedServer) pageFunc {
			return func(_ int, req backendrpc.ListChangesRequest) (backendrpc.ListChangesResponse, error) {
				out, err := list(s, req.Since, req.Limit)
				if len(out.Changes) == 2 {
					out.Changes[1] = out.Changes[0]
				}
				return out, err
			}
		}},
		{"an empty page before the end", func(s *pagedServer) pageFunc {
			return func(asked int, req backendrpc.ListChangesRequest) (backendrpc.ListChangesResponse, error) {
				out, err := list(s, req.Since, req.Limit)
				if asked > 1 {
					out.Changes = nil
				}
				return out, err
			}
		}},
		{"the head goes back", func(s *pagedServer) pageFunc {
			return func(asked int, req backendrpc.ListChangesRequest) (backendrpc.ListChangesResponse, error) {
				out, err := list(s, req.Since, req.Limit)
				out.Head -= int64(asked - 1)
				return out, err
			}
		}},
	}
	for _, server := range servers {
		t.Run(server.name, func(t *testing.T) {
			ctx := context.Background()
			s, e, local, state, scope := followers(t)
			s.page = server.pages(s)
			before, _ := state.LoadCursor(scope)
			applied, snapshots := local.liveApplyCount, local.snapshotCount

			if err := e.SyncOnce(ctx); !errors.Is(err, ErrChangesOutOfOrder) {
				t.Fatalf("the sync ended with %v", err)
			}
			after, _ := state.LoadCursor(scope)
			if after.AppliedSeq != before.AppliedSeq || local.liveApplyCount != applied || local.snapshotCount != snapshots {
				t.Errorf("something was applied: from %d to %d", before.AppliedSeq, after.AppliedSeq)
			}
			if s.asked > 3 {
				t.Errorf("asked %d times", s.asked)
			}
			if e.Status().Phase != syncstate.PhaseError || e.NextRetryDelay() <= 0 {
				t.Errorf("no pause before the next try: %+v", e.Status())
			}

			// The server is well again.
			s.page = nil
			if err := e.SyncOnce(ctx); err != nil {
				t.Fatal(err)
			}
			checkBought(t, local, bought...)
		})
	}
}

// A new device reads the changes after the snapshot the same way.
func TestANewDeviceStopsAtChangesOutOfOrder(t *testing.T) {
	s, _, _, _, scope := followers(t)
	s.page = func(_ int, req backendrpc.ListChangesRequest) (backendrpc.ListChangesResponse, error) {
		return s.memBlobSyncServer.ListChanges(context.Background(), backendrpc.ListChangesRequest{Workspace: req.Workspace, Since: 1, Limit: 2})
	}
	local, state := newSQLiteLocalAdapter(t), newMemStateStore()
	e, err := New(Config{Scope: scope, DeviceID: "dev-c", PageLimit: 2}, s, &fakeCipher{}, local, state)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.SyncOnce(context.Background()); !errors.Is(err, ErrChangesOutOfOrder) {
		t.Fatalf("the sync ended with %v", err)
	}
	if cursor, _ := state.LoadCursor(scope); cursor.AppliedSeq != 0 || local.snapshotCount != 0 {
		t.Error("a part of the household was applied")
	}
	s.page = nil
	if err := e.SyncOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	checkBought(t, local, bought...)
}

// The server's copy that a person compares with their own is never made of a part of the changes.
func TestTheServersCopyNeedsEveryChange(t *testing.T) {
	s, e, local, state, scope := followers(t)
	e.cfg.HasLocalDataset = func() bool { return true }
	e.cfg.PreserveConflict = func(context.Context, StoredConflict, []byte) error { return nil }
	s.page = func(asked int, req backendrpc.ListChangesRequest) (backendrpc.ListChangesResponse, error) {
		if asked > 3 { // the changes themselves came well, and now those for the copy
			req.Since = 1
		}
		return s.memBlobSyncServer.ListChanges(context.Background(), req)
	}
	if err := e.SyncOnce(context.Background()); !errors.Is(err, ErrChangesOutOfOrder) {
		t.Fatalf("the sync ended with %v", err)
	}
	if conflict, _ := state.LoadConflict(scope); conflict != nil || local.snapshotCount != 1 {
		t.Error("a part of the server's copy was kept")
	}
}

func TestLeavingEndsTheListOfChanges(t *testing.T) {
	s, e, _, state, scope := followers(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.page = func(_ int, req backendrpc.ListChangesRequest) (backendrpc.ListChangesResponse, error) {
		cancel()
		return s.memBlobSyncServer.ListChanges(context.Background(), req)
	}
	if err := e.SyncOnce(ctx); !errors.Is(err, context.Canceled) || s.asked != 1 {
		t.Fatalf("ended with %v after %d questions", err, s.asked)
	}
	if cursor, _ := state.LoadCursor(scope); cursor.AppliedSeq != 1 {
		t.Errorf("applied up to %d", cursor.AppliedSeq)
	}
}

// A change that joins the log while the server answers is past the head the server names. It is
// applied, and not asked for again.
func TestAChangePastTheHeadIsAppliedOnce(t *testing.T) {
	s, e, local, state, scope := followers(t)
	s.page = func(_ int, req backendrpc.ListChangesRequest) (backendrpc.ListChangesResponse, error) {
		req.Limit = 100
		out, err := s.memBlobSyncServer.ListChanges(context.Background(), req)
		out.Head--
		return out, err
	}
	if err := e.SyncOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	checkBought(t, local, bought...)
	if cursor, _ := state.LoadCursor(scope); cursor.AppliedSeq != 7 {
		t.Errorf("applied up to %d, want 7", cursor.AppliedSeq)
	}
}
