// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine"
	"github.com/monstercameron/CashFlux/internal/syncstate"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

type wasmMemServer struct {
	mu      sync.Mutex
	head    map[string]int64
	changes map[string][]backendrpc.BlobChange
	snaps   map[string]backendrpc.GetSnapshotResponse
}

func newWasmMemServer() *wasmMemServer {
	return &wasmMemServer{
		head:    map[string]int64{},
		changes: map[string][]backendrpc.BlobChange{},
		snaps:   map[string]backendrpc.GetSnapshotResponse{},
	}
}

func (s *wasmMemServer) AppendChanges(_ context.Context, req backendrpc.AppendChangesRequest) (backendrpc.AppendChangesResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	head := s.head[req.Workspace]
	if req.ExpectedHead != nil && *req.ExpectedHead != head {
		return backendrpc.AppendChangesResponse{Stale: true, Head: head}, nil
	}
	seqs := make([]int64, 0, len(req.Changes))
	for _, ch := range req.Changes {
		var found int64
		for _, prev := range s.changes[req.Workspace] {
			if prev.ChangeID == ch.ChangeID {
				found = prev.Seq
				break
			}
		}
		if found > 0 {
			seqs = append(seqs, found)
			continue
		}
		head++
		ch.Seq = head
		s.changes[req.Workspace] = append(s.changes[req.Workspace], ch)
		s.head[req.Workspace] = head
		seqs = append(seqs, head)
	}
	return backendrpc.AppendChangesResponse{Seqs: seqs, Head: head}, nil
}

func (s *wasmMemServer) ListChanges(_ context.Context, req backendrpc.ListChangesRequest) (backendrpc.ListChangesResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	head := s.head[req.Workspace]
	var out []backendrpc.BlobChange
	for _, ch := range s.changes[req.Workspace] {
		if ch.Seq > req.Since {
			out = append(out, ch)
			if req.Limit > 0 && len(out) >= req.Limit {
				break
			}
		}
	}
	return backendrpc.ListChangesResponse{Head: head, Changes: out}, nil
}

func (s *wasmMemServer) PutSnapshot(_ context.Context, req backendrpc.PutSnapshotRequest) (backendrpc.PutSnapshotResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.snaps[req.Workspace]
	if req.CoversSeq < cur.CoversSeq {
		return backendrpc.PutSnapshotResponse{Accepted: false}, nil
	}
	s.snaps[req.Workspace] = backendrpc.GetSnapshotResponse{
		Found:     true,
		CoversSeq: req.CoversSeq,
		Blob:      append([]byte(nil), req.Blob...),
	}
	return backendrpc.PutSnapshotResponse{Accepted: true}, nil
}

func (s *wasmMemServer) GetSnapshot(_ context.Context, req backendrpc.GetSnapshotRequest) (backendrpc.GetSnapshotResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	snap := s.snaps[req.Workspace]
	snap.Blob = append([]byte(nil), snap.Blob...)
	return snap, nil
}

type wasmPlainCipher struct{}

func (wasmPlainCipher) Ready() error { return nil }
func (wasmPlainCipher) Encrypt(_ context.Context, p []byte) ([]byte, error) {
	return append([]byte(nil), p...), nil
}
func (wasmPlainCipher) Decrypt(_ context.Context, c []byte) ([]byte, error) {
	return append([]byte(nil), c...), nil
}

type wasmLocalStore struct{ db *store.SQLiteStore }

func (l *wasmLocalStore) ExportRedactedJSON() ([]byte, error) {
	ds, err := l.db.Snapshot()
	if err != nil {
		return nil, err
	}
	return store.Export(ds)
}

func (l *wasmLocalStore) Units() (currency.Units, error) {
	s, err := l.db.GetSettings()
	return s.TwoDecimals, err
}

func (l *wasmLocalStore) ApplyRemoteChanges(changes []store.RecordChange, units currency.Units) error {
	return l.db.ReplayFrom(changes, units)
}

func (l *wasmLocalStore) ApplyRemoteSnapshot(raw []byte) error {
	ds, err := store.Import(raw)
	if err != nil {
		return err
	}
	return l.db.Load(ds)
}

type wasmMemState struct {
	mu        sync.Mutex
	cursors   map[conflictcheckpoint.Scope]syncengine.WorkspaceCursor
	outbox    []syncengine.OutboxEntry
	conflicts map[conflictcheckpoint.Scope]syncengine.StoredConflict
}

func newWasmMemState() *wasmMemState {
	return &wasmMemState{
		cursors:   map[conflictcheckpoint.Scope]syncengine.WorkspaceCursor{},
		conflicts: map[conflictcheckpoint.Scope]syncengine.StoredConflict{},
	}
}

func (s *wasmMemState) LoadCursor(scope conflictcheckpoint.Scope) (syncengine.WorkspaceCursor, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.cursors[scope]
	if !ok {
		return syncengine.WorkspaceCursor{ServerID: scope.ServerID, AccountID: scope.AccountID, WorkspaceID: scope.WorkspaceID}, nil
	}
	return c, nil
}

func (s *wasmMemState) SaveCursor(c syncengine.WorkspaceCursor) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cursors[c.Scope()] = c
	return nil
}

func (s *wasmMemState) LoadOutbox() ([]syncengine.OutboxEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]syncengine.OutboxEntry(nil), s.outbox...), nil
}

func (s *wasmMemState) SaveOutbox(entries []syncengine.OutboxEntry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.outbox = append([]syncengine.OutboxEntry(nil), entries...)
	return nil
}

func (s *wasmMemState) LoadConflict(scope conflictcheckpoint.Scope) (*syncengine.StoredConflict, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.conflicts[scope]
	if !ok {
		return nil, nil
	}
	cp := c
	return &cp, nil
}

func (s *wasmMemState) SaveConflict(c syncengine.StoredConflict) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.conflicts[c.Checkpoint.Scope] = c
	return nil
}

func (s *wasmMemState) ClearConflict(scope conflictcheckpoint.Scope) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.conflicts, scope)
	return nil
}

func wasmDelta(t *testing.T, db *store.SQLiteStore, fn func()) []store.RecordChange {
	t.Helper()
	before, err := db.ChangeCursor()
	if err != nil {
		t.Fatal(err)
	}
	fn()
	_, changes, err := db.ChangesSince(before)
	if err != nil {
		t.Fatal(err)
	}
	return changes
}

func wasmSeedBase(t *testing.T, db *store.SQLiteStore, now time.Time) {
	t.Helper()
	if err := db.PutAccount(domain.Account{
		ID: "acc-1", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
		Currency: "USD", OpeningBalance: money.New(50000, "USD"),
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.PutCategory(domain.Category{ID: "cat-1", Name: "Food", Kind: domain.CategoryKind("expense")}); err != nil {
		t.Fatal(err)
	}
	if err := db.PutTransaction(domain.Transaction{
		ID: "tx-base", AccountID: "acc-1", CategoryID: "cat-1",
		Date: now, Amount: money.New(-1000, "USD"), Payee: "Base", Desc: "Base",
	}); err != nil {
		t.Fatal(err)
	}
}

func wasmTxPayees(t *testing.T, db *store.SQLiteStore) map[string]string {
	t.Helper()
	rows, err := db.ListTransactions()
	if err != nil {
		t.Fatal(err)
	}
	out := make(map[string]string, len(rows))
	for _, r := range rows {
		out[r.ID] = r.Payee
	}
	return out
}

func TestV2CombineDisjointOfflineEditsAndMultipleRounds(t *testing.T) {
	oldStatus := lsGet(syncStatusKey)
	t.Cleanup(func() { browserstore.SetMemory(syncStatusKey, oldStatus) })
	oldHad := hadLocalDataset
	hadLocalDataset = true
	t.Cleanup(func() { hadLocalDataset = oldHad })

	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	for _, order := range []string{"A-then-B", "B-then-A"} {
		t.Run(order, func(t *testing.T) {
			scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-combine-" + order}
			srv := newWasmMemServer()

			dbA, err := store.NewMemory()
			if err != nil {
				t.Fatal(err)
			}
			defer dbA.Close()
			dbB, err := store.NewMemory()
			if err != nil {
				t.Fatal(err)
			}
			defer dbB.Close()
			wasmSeedBase(t, dbA, now)

			stateA, stateB := newWasmMemState(), newWasmMemState()
			engA, err := newV2EngineForScope(scope, srv, wasmPlainCipher{}, &wasmLocalStore{db: dbA}, stateA)
			if err != nil {
				t.Fatal(err)
			}
			engB, err := newV2EngineForScope(scope, srv, wasmPlainCipher{}, &wasmLocalStore{db: dbB}, stateB)
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			if err := engA.SyncOnce(ctx); err != nil {
				t.Fatalf("A seed: %v", err)
			}
			if err := engB.SyncOnce(ctx); err != nil {
				t.Fatalf("B join: %v", err)
			}

			// Both devices make disjoint offline edits across two rounds without conflicts.
			for _, round := range []struct{ id, payee string }{{"1", "One"}, {"2", "Two"}} {
				dA := wasmDelta(t, dbA, func() {
					if err := dbA.PutTransaction(domain.Transaction{
						ID: "tx-a-" + round.id, AccountID: "acc-1", CategoryID: "cat-1",
						Date: now, Amount: money.New(-500, "USD"), Payee: "A-" + round.payee, Desc: "A-" + round.payee,
					}); err != nil {
						t.Fatal(err)
					}
				})
				if err := engA.EnqueueRecords("chg-a-"+round.id, dA); err != nil {
					t.Fatal(err)
				}
				dB := wasmDelta(t, dbB, func() {
					if err := dbB.PutTransaction(domain.Transaction{
						ID: "tx-b-" + round.id, AccountID: "acc-1", CategoryID: "cat-1",
						Date: now, Amount: money.New(-700, "USD"), Payee: "B-" + round.payee, Desc: "B-" + round.payee,
					}); err != nil {
						t.Fatal(err)
					}
				})
				if err := engB.EnqueueRecords("chg-b-"+round.id, dB); err != nil {
					t.Fatal(err)
				}
				if order == "A-then-B" {
					if err := engA.SyncOnce(ctx); err != nil {
						t.Fatalf("A sync round %s: %v", round.id, err)
					}
					if err := engB.SyncOnce(ctx); err != nil {
						t.Fatalf("B merge round %s: %v", round.id, err)
					}
					if err := engA.SyncOnce(ctx); err != nil {
						t.Fatalf("A pull round %s: %v", round.id, err)
					}
				} else {
					if err := engB.SyncOnce(ctx); err != nil {
						t.Fatalf("B sync round %s: %v", round.id, err)
					}
					if err := engA.SyncOnce(ctx); err != nil {
						t.Fatalf("A merge round %s: %v", round.id, err)
					}
					if err := engB.SyncOnce(ctx); err != nil {
						t.Fatalf("B pull round %s: %v", round.id, err)
					}
				}
			}

			for name, db := range map[string]*store.SQLiteStore{"A": dbA, "B": dbB} {
				got := wasmTxPayees(t, db)
				for _, id := range []string{"tx-base", "tx-a-1", "tx-b-1", "tx-a-2", "tx-b-2"} {
					if got[id] == "" {
						t.Errorf("%s missing %s (%v)", name, id, got)
					}
				}
			}
			if c, _ := stateA.LoadConflict(scope); c != nil {
				t.Fatalf("A raised unexpected conflict: %+v", c.CollidingKeys)
			}
			if c, _ := stateB.LoadConflict(scope); c != nil {
				t.Fatalf("B raised unexpected conflict: %+v", c.CollidingKeys)
			}
		})
	}
}

func TestV2CombineOldWholeCopyNeverOverwritten(t *testing.T) {
	oldApp := appstate.Default
	oldHad := hadLocalDataset
	oldSample := uistate.SampleActive()
	oldStale := staleDatasetBlocked
	oldMyGen := datasetMyGen
	t.Cleanup(func() {
		appstate.Default = oldApp
		hadLocalDataset = oldHad
		uistate.SetSampleActive(oldSample)
		staleDatasetBlocked = oldStale
		datasetMyGen = oldMyGen
	})

	a, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Store().Close() })
	appstate.Default = a
	hadLocalDataset = true
	uistate.SetSampleActive(false)
	staleDatasetBlocked = false
	datasetMyGen = readDatasetGen()
	scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-old-whole"}

	// Seed a real household record locally so it is non-bare.
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	if err := a.PutAccount(domain.Account{
		ID: "acc-old", Name: "Old Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(10000, "USD"),
	}); err != nil {
		t.Fatal(err)
	}
	if err := a.PutCategory(domain.Category{ID: "cat-old", Name: "Old Cat", Kind: domain.CategoryKind("expense")}); err != nil {
		t.Fatal(err)
	}
	if err := a.PutTransaction(domain.Transaction{
		ID: "tx-old-whole", AccountID: "acc-old", CategoryID: "cat-old",
		Date: now, Amount: money.New(-4200, "USD"), Payee: "Old Local Copy", Desc: "Old Local Copy",
	}); err != nil {
		t.Fatal(err)
	}

	// Build a server snapshot that does NOT have tx-old-whole.
	srv := newWasmMemServer()
	otherDB, err := store.NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer otherDB.Close()
	wasmSeedBase(t, otherDB, now)
	if err := otherDB.PutTransaction(domain.Transaction{
		ID: "tx-server-only", AccountID: "acc-1", CategoryID: "cat-1",
		Date: now, Amount: money.New(-8800, "USD"), Payee: "Server Copy", Desc: "Server Copy",
	}); err != nil {
		t.Fatal(err)
	}
	otherEng, err := newV2EngineForScope(scope, srv, wasmPlainCipher{}, &wasmLocalStore{db: otherDB}, newWasmMemState())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := otherEng.SyncOnce(ctx); err != nil {
		t.Fatalf("server seed: %v", err)
	}

	// Local device has AppliedSeq == 0 and empty outbox.
	localState := newWasmMemState()
	localEng, err := newV2EngineForScope(scope, srv, wasmPlainCipher{}, &wasmLocalStore{db: a.Store()}, localState)
	if err != nil {
		t.Fatal(err)
	}
	if err := localEng.StageWholeCopyIfFirstSync(); err != nil {
		t.Fatalf("StageWholeCopyIfFirstSync: %v", err)
	}
	outbox, _ := localState.LoadOutbox()
	if len(outbox) != 1 || outbox[0].Kind != syncengine.BatchKindSnapshot {
		t.Fatalf("expected 1 staged snapshot in outbox, got %+v", outbox)
	}
	if err := localEng.SyncOnce(ctx); err != nil {
		t.Fatalf("local SyncOnce: %v", err)
	}
	if localEng.Status().Phase != syncstate.PhaseConflict {
		t.Fatalf("old whole copy phase=%q, want conflict instead of silent overwrite", localEng.Status().Phase)
	}
	if _, err := localEng.ResolveMerge(ctx, syncengine.PreferLocal); err != nil {
		t.Fatalf("ResolveMerge: %v", err)
	}
	got := wasmTxPayees(t, a.Store())
	if got["tx-old-whole"] != "Old Local Copy" || got["tx-server-only"] != "Server Copy" {
		t.Fatalf("merged old whole copy missing records: %v", got)
	}

	// A sample device must never stage a snapshot.
	uistate.SetSampleActive(true)
	sampleState := newWasmMemState()
	sampleEng, err := newV2EngineForScope(scope, srv, wasmPlainCipher{}, &wasmLocalStore{db: a.Store()}, sampleState)
	if err != nil {
		t.Fatal(err)
	}
	if err := sampleEng.StageWholeCopyIfFirstSync(); err != nil {
		t.Fatalf("StageWholeCopyIfFirstSync(sample): %v", err)
	}
	if entries, _ := sampleState.LoadOutbox(); len(entries) != 0 {
		t.Fatalf("sample device staged %d outbox entries", len(entries))
	}
}

func TestV2CombinePreCombineCopyKeptOnceAndHalfwayFailureIsAllOrNothing(t *testing.T) {
	a, commits, scope := unsentHousehold(t)
	drainCommits(t, commits)
	saveUnsent(t, a, commits)
	oldHad := hadLocalDataset
	oldSample := uistate.SampleActive()
	hadLocalDataset = true
	uistate.SetSampleActive(false)
	preKey := v2ScopeKey(v2PreCombineKeyPrefix, scope)
	oldPre := browserstore.GetString(preKey)
	browserstore.SetMemory(preKey, "")
	t.Cleanup(func() {
		hadLocalDataset = oldHad
		uistate.SetSampleActive(oldSample)
		browserstore.SetMemory(preKey, oldPre)
	})

	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	if err := a.PutAccount(domain.Account{
		ID: "acc-pre", Name: "Before Combine", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(12345, "USD"),
	}); err != nil {
		t.Fatal(err)
	}
	saveUnsent(t, a, commits)
	// Simulate unsent having already moved into the outbox before remote apply runs.
	solp22Batch(t, map[string]string{v2ScopeKey(v2UnsentKeyPrefix, scope): ""}, nil)

	adapter := v2LocalDatasetAdapter{scope: scope}
	// Remote change 1: add acc-remote-1.
	remoteDB, err := store.NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer remoteDB.Close()
	delta1 := wasmDelta(t, remoteDB, func() {
		if err := remoteDB.PutAccount(domain.Account{
			ID: "acc-remote-1", Name: "Remote One", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
			Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(1000, "USD"),
		}); err != nil {
			t.Fatal(err)
		}
	})

	// Capture the first pre-combine copy; verify commitLiveAppliedCheckpointWithPreCombineAt
	// failure writes neither checkpoint nor pre-combine copy.
	gotPreKey, gotPreRaw, err := adapter.capturePreCombine(a)
	if err != nil || gotPreKey != preKey || len(gotPreRaw) == 0 {
		t.Fatalf("capturePreCombine = (%q, %d bytes, %v)", gotPreKey, len(gotPreRaw), err)
	}
	if bytes.Contains(gotPreRaw, []byte("acc-remote-1")) {
		t.Fatal("pre-combine copy already contains remote account")
	}

	origCursor := hydratedRecordCursor
	origGen := datasetMyGen
	origRev := hydratedRecordRevision
	oldCheckpointBatch := v2CheckpointBatch
	t.Cleanup(func() { v2CheckpointBatch = oldCheckpointBatch })
	var sawPreKey bool
	failErr := errors.New("quota exceeded")
	v2CheckpointBatch = func(values, _ map[string]string, done func(error)) {
		sawPreKey = values[preKey] != ""
		done(failErr)
	}
	if err := commitLiveAppliedCheckpointWithPreCombineAt(a, scope, origCursor, origRev, gotPreKey, gotPreRaw); !errors.Is(err, failErr) {
		t.Fatalf("commitLiveAppliedCheckpointWithPreCombineAt = %v, want %v", err, failErr)
	}
	if !sawPreKey {
		t.Fatal("expected pre-combine copy inside the same atomic SetSecureBatch transaction")
	}
	if browserstore.GetString(preKey) != "" {
		t.Fatal("failed atomic commit still persisted pre-combine copy")
	}
	if datasetMyGen != origGen || hydratedRecordCursor != origCursor {
		t.Fatal("failed atomic commit mutated generation or cursor")
	}
	v2CheckpointBatch = oldCheckpointBatch

	// Conflicting currency decimals during ApplyRemoteChanges must roll back in SQLite and write nothing.
	badUnitsDB, err := store.NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer badUnitsDB.Close()
	badDelta := wasmDelta(t, badUnitsDB, func() {
		if err := badUnitsDB.PutAccount(domain.Account{
			ID: "acc-bad-krw", Name: "KRW Account", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
			Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "KRW", OpeningBalance: money.New(1000, "KRW"),
		}); err != nil {
			t.Fatal(err)
		}
	})
	if err := a.PutAccount(domain.Account{
		ID: "acc-local-krw", Name: "Local KRW", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "KRW", OpeningBalance: money.New(500, "KRW"),
	}); err != nil {
		t.Fatal(err)
	}
	saveUnsent(t, a, commits)
	solp22Batch(t, map[string]string{v2ScopeKey(v2UnsentKeyPrefix, scope): ""}, nil)
	if err := adapter.ApplyRemoteChanges(badDelta, currency.Units{"KRW"}); !errors.Is(err, store.ErrOtherDecimals) {
		t.Fatalf("ApplyRemoteChanges with conflicting decimals = %v, want ErrOtherDecimals", err)
	}
	if browserstore.GetString(preKey) != "" {
		t.Fatal("rejected decimal-mismatch apply persisted pre-combine copy")
	}
	for _, acc := range a.Accounts() {
		if acc.ID == "acc-bad-krw" {
			t.Fatal("rejected decimal-mismatch apply mutated in-memory store")
		}
	}

	// Now let the first combine succeed and verify pre-combine copy is persisted.
	if err := adapter.ApplyRemoteChanges(delta1, nil); err != nil {
		t.Fatalf("first ApplyRemoteChanges: %v", err)
	}
	browserstore.Barrier()
	firstPre := browserstore.GetString(preKey)
	if firstPre == "" || !strings.Contains(firstPre, "acc-pre") || strings.Contains(firstPre, "acc-remote-1") {
		t.Fatalf("unexpected pre-combine copy: %q", firstPre)
	}

	// Second combine must leave the first pre-combine copy untouched.
	delta2 := wasmDelta(t, remoteDB, func() {
		if err := remoteDB.PutAccount(domain.Account{ID: "acc-remote-2", Name: "Remote Two", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(2000, "USD")}); err != nil {
			t.Fatal(err)
		}
	})
	if gotKey2, _, err := adapter.capturePreCombine(a); err != nil || gotKey2 != "" {
		t.Fatalf("second capturePreCombine = (%q, %v), want empty", gotKey2, err)
	}
	_ = now
	_ = delta2
}

func TestV2CombinePreserveAndResolveRefusesWhenArchiveFails(t *testing.T) {
	a, commits, scope := unsentHousehold(t)
	drainCommits(t, commits)
	saveUnsent(t, a, commits)
	confirmSignIn(true)
	t.Cleanup(func() { confirmSignIn(false) })

	oldArchiveCommit := v2ArchiveCommit
	t.Cleanup(func() { v2ArchiveCommit = oldArchiveCommit })
	archiveErr := errors.New("archive full")
	v2ArchiveCommit = func(_, _ map[string]string, done func(error)) {
		done(archiveErr)
	}

	indexKey := v2ArchiveScopeKey(v2ArchiveIndexPrefix, scope)
	oldIndex := browserstore.GetString(indexKey)
	browserstore.SetMemory(indexKey, "")
	t.Cleanup(func() { browserstore.SetMemory(indexKey, oldIndex) })

	localJSON, err := a.ExportJSON()
	if err != nil {
		t.Fatal(err)
	}
	state := newWasmMemState()
	conflict := syncengine.StoredConflict{
		Checkpoint: conflictcheckpoint.Checkpoint{
			ID:    "c-1",
			Scope: scope,
			State: conflictcheckpoint.StateKept,
		},
		LocalJSON:     json.RawMessage(localJSON),
		ServerJSON:    json.RawMessage(localJSON),
		ServerHeadSeq: 1,
	}
	if err := state.SaveConflict(conflict); err != nil {
		t.Fatal(err)
	}
	srv := newWasmMemServer()
	eng, err := newV2EngineForScope(scope, srv, wasmPlainCipher{}, &wasmLocalStore{db: a.Store()}, state)
	if err != nil {
		t.Fatal(err)
	}

	resolved := false
	err = preserveAndResolveV2Conflict(context.Background(), eng, func() error {
		resolved = true
		return nil
	})
	if !errors.Is(err, archiveErr) {
		t.Fatalf("preserveAndResolveV2Conflict = %v, want %v", err, archiveErr)
	}
	if resolved {
		t.Fatal("resolve callback ran despite archive failure")
	}
	if still, _ := state.LoadConflict(scope); still == nil || still.Checkpoint.ID != "c-1" {
		t.Fatalf("conflict lost after archive failure: %+v", still)
	}
	if browserstore.GetString(indexKey) != "" {
		t.Fatal("failed archive modified archive index")
	}
}
