// SPDX-License-Identifier: MIT

package syncengine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncstate"
)

func TestStageWholeCopyIfFirstSync(t *testing.T) {
	scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-stage"}
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)

	newEng := func(t *testing.T, seed, hasLocal, sample bool) (*Engine, *memStateStore, *sqliteLocalAdapter) {
		t.Helper()
		local := newSQLiteLocalAdapter(t)
		if seed {
			seedHousehold(t, local.db)
		}
		st := newMemStateStore()
		eng, err := New(Config{
			Scope:           scope,
			DeviceID:        "dev-1",
			Now:             func() time.Time { return now },
			HasLocalDataset: func() bool { return hasLocal },
			IsSample:        func() bool { return sample },
		}, newMemBlobSyncServer(), &fakeCipher{}, local, st)
		if err != nil {
			t.Fatal(err)
		}
		return eng, st, local
	}

	t.Run("stages non-bare household on first sync", func(t *testing.T) {
		eng, st, _ := newEng(t, true, true, false)
		if err := eng.StageWholeCopyIfFirstSync(); err != nil {
			t.Fatalf("StageWholeCopyIfFirstSync: %v", err)
		}
		entries, _ := st.LoadOutbox()
		if len(entries) != 1 || entries[0].Kind != BatchKindSnapshot {
			t.Fatalf("expected 1 snapshot outbox entry, got %+v", entries)
		}
		// Calling again with non-empty outbox is a no-op.
		if err := eng.StageWholeCopyIfFirstSync(); err != nil {
			t.Fatalf("second StageWholeCopyIfFirstSync: %v", err)
		}
		if entries, _ := st.LoadOutbox(); len(entries) != 1 {
			t.Fatalf("expected idempotent staging, got %d entries", len(entries))
		}
	})

	t.Run("skips bare, sample, no-local, synced, and conflicted states", func(t *testing.T) {
		// Bare household.
		bareEng, bareSt, _ := newEng(t, false, true, false)
		if err := bareEng.StageWholeCopyIfFirstSync(); err != nil {
			t.Fatal(err)
		}
		if entries, _ := bareSt.LoadOutbox(); len(entries) != 0 {
			t.Fatalf("bare household staged %d entries", len(entries))
		}

		// Sample household.
		sampleEng, sampleSt, _ := newEng(t, true, true, true)
		if err := sampleEng.StageWholeCopyIfFirstSync(); err != nil {
			t.Fatal(err)
		}
		if entries, _ := sampleSt.LoadOutbox(); len(entries) != 0 {
			t.Fatalf("sample household staged %d entries", len(entries))
		}

		// HasLocalDataset == false.
		noLocalEng, noLocalSt, _ := newEng(t, true, false, false)
		if err := noLocalEng.StageWholeCopyIfFirstSync(); err != nil {
			t.Fatal(err)
		}
		if entries, _ := noLocalSt.LoadOutbox(); len(entries) != 0 {
			t.Fatalf("no-local household staged %d entries", len(entries))
		}

		// Already synced (AppliedSeq > 0).
		syncedEng, syncedSt, _ := newEng(t, true, true, false)
		_ = syncedSt.SaveCursor(WorkspaceCursor{ServerID: scope.ServerID, AccountID: scope.AccountID, WorkspaceID: scope.WorkspaceID, AppliedSeq: 3})
		if err := syncedEng.StageWholeCopyIfFirstSync(); err != nil {
			t.Fatal(err)
		}
		if entries, _ := syncedSt.LoadOutbox(); len(entries) != 0 {
			t.Fatalf("already-synced household staged %d entries", len(entries))
		}

		// Open conflict.
		confEng, confSt, _ := newEng(t, true, true, false)
		_ = confSt.SaveConflict(StoredConflict{Checkpoint: conflictcheckpoint.Checkpoint{ID: "c-1", Scope: scope, State: conflictcheckpoint.StateKept}})
		if err := confEng.StageWholeCopyIfFirstSync(); err != nil {
			t.Fatal(err)
		}
		if entries, _ := confSt.LoadOutbox(); len(entries) != 0 {
			t.Fatalf("conflicted household staged %d entries", len(entries))
		}
	})
}

func TestResolveAfterPreserve(t *testing.T) {
	scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-preserve"}
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	local := newSQLiteLocalAdapter(t)
	seedHousehold(t, local.db)
	st := newMemStateStore()
	eng, err := New(Config{
		Scope:    scope,
		DeviceID: "dev-1",
		Now:      func() time.Time { return now },
	}, newMemBlobSyncServer(), &fakeCipher{}, local, st)
	if err != nil {
		t.Fatal(err)
	}

	// No active conflict.
	if err := eng.ResolveAfterPreserve(context.Background(), func(StoredConflict, []byte) error {
		t.Fatal("preserve should not run without conflict")
		return nil
	}, func() error {
		t.Fatal("resolve should not run without conflict")
		return nil
	}); !errors.Is(err, ErrNoActiveConflict) {
		t.Fatalf("no conflict = %v, want ErrNoActiveConflict", err)
	}

	// Seed an active conflict.
	raw, err := local.ExportRedactedJSON()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SaveConflict(StoredConflict{
		Checkpoint: conflictcheckpoint.Checkpoint{ID: "c-1", Scope: scope, State: conflictcheckpoint.StateKept},
		LocalJSON:  json.RawMessage(raw),
		ServerJSON: json.RawMessage(raw),
	}); err != nil {
		t.Fatal(err)
	}

	// Preserve failure blocks resolve.
	wantErr := errors.New("archive full")
	resolved := false
	err = eng.ResolveAfterPreserve(context.Background(), func(got StoredConflict, localJSON []byte) error {
		if got.Checkpoint.ID != "c-1" || len(localJSON) == 0 {
			t.Fatalf("unexpected preserve args: %+v (%d bytes)", got.Checkpoint, len(localJSON))
		}
		return wantErr
	}, func() error {
		resolved = true
		return nil
	})
	if !errors.Is(err, wantErr) || resolved {
		t.Fatalf("preserve failure: err=%v resolved=%v, want %v / false", err, resolved, wantErr)
	}

	// Preserve success calls resolve.
	if err := eng.ResolveAfterPreserve(context.Background(), func(StoredConflict, []byte) error {
		return nil
	}, func() error {
		resolved = true
		return nil
	}); err != nil || !resolved {
		t.Fatalf("preserve success: err=%v resolved=%v, want nil / true", err, resolved)
	}

	// Cancelled context fails before touching state.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := eng.ResolveAfterPreserve(ctx, func(StoredConflict, []byte) error {
		t.Fatal("preserve ran on cancelled context")
		return nil
	}, func() error {
		t.Fatal("resolve ran on cancelled context")
		return nil
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled context = %v, want context.Canceled", err)
	}

	// Conflict replaced while preserve runs blocks resolve.
	resolved = false
	err = eng.ResolveAfterPreserve(context.Background(), func(StoredConflict, []byte) error {
		return st.SaveConflict(StoredConflict{
			Checkpoint: conflictcheckpoint.Checkpoint{ID: "c-2", Scope: scope, State: conflictcheckpoint.StateKept},
			LocalJSON:  json.RawMessage(raw),
			ServerJSON: json.RawMessage(raw),
		})
	}, func() error {
		resolved = true
		return nil
	})
	if !errors.Is(err, ErrNoActiveConflict) || resolved {
		t.Fatalf("changed conflict during preserve: err=%v resolved=%v, want ErrNoActiveConflict / false", err, resolved)
	}
	_ = syncstate.PhaseConflict
}

// countingSnapshotServer wraps memBlobSyncServer so tests can observe every snapshot
// batch appended alongside concurrent StageWholeCopyIfFirstSync / RequestSync / Enqueue calls.
type countingSnapshotServer struct {
	*memBlobSyncServer
	mu          sync.Mutex
	snapAppends int
}

func (s *countingSnapshotServer) AppendChanges(ctx context.Context, req backendrpc.AppendChangesRequest) (backendrpc.AppendChangesResponse, error) {
	if req.Snapshot {
		s.mu.Lock()
		s.snapAppends++
		s.mu.Unlock()
	}
	return s.memBlobSyncServer.AppendChanges(ctx, req)
}

func (s *countingSnapshotServer) snapshotCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snapAppends
}

// syncMemStateStore guards memStateStore for concurrent goroutine tests (memStateStore itself is unlocked).
type syncMemStateStore struct {
	mu sync.Mutex
	*memStateStore
}

func (s *syncMemStateStore) LoadCursor(scope conflictcheckpoint.Scope) (WorkspaceCursor, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.memStateStore.LoadCursor(scope)
}

func (s *syncMemStateStore) SaveCursor(c WorkspaceCursor) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.memStateStore.SaveCursor(c)
}

func (s *syncMemStateStore) LoadOutbox() ([]OutboxEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.memStateStore.LoadOutbox()
}

func (s *syncMemStateStore) SaveOutbox(entries []OutboxEntry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.memStateStore.SaveOutbox(entries)
}

func (s *syncMemStateStore) LoadConflict(scope conflictcheckpoint.Scope) (*StoredConflict, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.memStateStore.LoadConflict(scope)
}

func (s *syncMemStateStore) SaveConflict(c StoredConflict) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.memStateStore.SaveConflict(c)
}

func (s *syncMemStateStore) ClearConflict(scope conflictcheckpoint.Scope) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.memStateStore.ClearConflict(scope)
}

type syncSQLiteLocalAdapter struct {
	mu sync.Mutex
	*sqliteLocalAdapter
}

func (l *syncSQLiteLocalAdapter) ExportRedactedJSON() ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.sqliteLocalAdapter.ExportRedactedJSON()
}

func (l *syncSQLiteLocalAdapter) ApplyRemoteChanges(changes []store.RecordChange, units currency.Units) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.sqliteLocalAdapter.ApplyRemoteChanges(changes, units)
}

func (l *syncSQLiteLocalAdapter) Units() (currency.Units, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.sqliteLocalAdapter.Units()
}

func (l *syncSQLiteLocalAdapter) ApplyRemoteSnapshot(snapshotJSON []byte) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.sqliteLocalAdapter.ApplyRemoteSnapshot(snapshotJSON)
}

// TestStageWholeCopyIfFirstSyncConcurrent runs StageWholeCopyIfFirstSync alongside
// RequestSync and EnqueueRecords so -race catches any deviceCounter race and proves
// at most one whole-copy snapshot is ever staged and never after first sync completes.
func TestStageWholeCopyIfFirstSyncConcurrent(t *testing.T) {
	scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-race"}
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	baseLocal := newSQLiteLocalAdapter(t)
	seedHousehold(t, baseLocal.db)
	local := &syncSQLiteLocalAdapter{sqliteLocalAdapter: baseLocal}
	st := &syncMemStateStore{memStateStore: newMemStateStore()}
	srv := &countingSnapshotServer{memBlobSyncServer: newMemBlobSyncServer()}

	// Intentionally omit NewID so StageWholeCopyIfFirstSync and RequestSync both hit e.deviceCounter.
	eng, err := New(Config{
		Scope:           scope,
		DeviceID:        "dev-race",
		Now:             func() time.Time { return now },
		HasLocalDataset: func() bool { return true },
	}, srv, &fakeCipher{}, local, st)
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	ctx := context.Background()
	for i := range 6 {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			for range 20 {
				if err := eng.StageWholeCopyIfFirstSync(); err != nil {
					t.Errorf("StageWholeCopyIfFirstSync(%d): %v", n, err)
				}
			}
		}(i)
	}
	for i := range 3 {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			for range 10 {
				if err := eng.RequestSync(ctx); err != nil {
					t.Errorf("RequestSync(%d): %v", n, err)
				}
			}
		}(i)
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := range 5 {
			txID := fmt.Sprintf("tx-race-%d", i)
			local.mu.Lock()
			delta := captureDelta(t, local.db, func() {
				if err := local.db.PutTransaction(domain.Transaction{
					ID: txID, AccountID: "acc-1", CategoryID: "cat-1",
					Date: now, Amount: money.New(-100, "USD"), Payee: txID, Desc: txID,
				}); err != nil {
					t.Errorf("PutTransaction: %v", err)
				}
			})
			local.mu.Unlock()
			if err := eng.EnqueueRecords(fmt.Sprintf("chg-race-%d", i), delta); err != nil {
				t.Errorf("EnqueueRecords(%d): %v", i, err)
			}
		}
	}()
	wg.Wait()

	// Drain any pending run and verify no late snapshot is queued afterwards.
	if err := eng.SyncOnce(ctx); err != nil {
		t.Fatalf("final SyncOnce: %v", err)
	}
	if err := eng.StageWholeCopyIfFirstSync(); err != nil {
		t.Fatalf("post-sync StageWholeCopyIfFirstSync: %v", err)
	}
	outbox, _ := st.LoadOutbox()
	for _, entry := range outbox {
		if entry.Kind == BatchKindSnapshot {
			t.Fatalf("found late snapshot entry in outbox after first sync: %+v", entry)
		}
	}
	if got := srv.snapshotCount(); got > 1 {
		t.Fatalf("snapshot appends = %d, want at most 1", got)
	}
}
