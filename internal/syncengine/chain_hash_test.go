// SPDX-License-Identifier: MIT

package syncengine

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"maps"
	"math/rand/v2"
	"sync"
	"testing"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/syncstate"
)

func testChainHash(prev string, seq int64, changeID string, blob []byte) string {
	bs := sha256.Sum256(blob)
	h := sha256.New()
	h.Write([]byte(prev))
	h.Write([]byte{0})
	var sb [8]byte
	binary.BigEndian.PutUint64(sb[:], uint64(seq))
	h.Write(sb[:])
	h.Write([]byte{0})
	h.Write([]byte(changeID))
	h.Write([]byte{0})
	h.Write(bs[:])
	return hex.EncodeToString(h.Sum(nil))
}

type chainBackup struct {
	head     int64
	headHash string
	changes  []backendrpc.BlobChange
	snap     backendrpc.GetSnapshotResponse
}

// chainMemServer models the v24 server chain-hash protocol completely in memory,
// with instant backup/restore and optional legacy mode (no hash fields returned).
type chainMemServer struct {
	mu           sync.Mutex
	changes      map[string][]backendrpc.BlobChange
	byChangeID   map[string]map[string]int
	head         map[string]int64
	headHash     map[string]string
	snapshots    map[string]backendrpc.GetSnapshotResponse
	legacyServer bool
	onList       func(req backendrpc.ListChangesRequest, resp backendrpc.ListChangesResponse) backendrpc.ListChangesResponse
	beforeAppend func(req backendrpc.AppendChangesRequest)
}

func newChainMemServer() *chainMemServer {
	return &chainMemServer{
		changes:    map[string][]backendrpc.BlobChange{},
		byChangeID: map[string]map[string]int{},
		head:       map[string]int64{},
		headHash:   map[string]string{},
		snapshots:  map[string]backendrpc.GetSnapshotResponse{},
	}
}

func (s *chainMemServer) backup(ws string) chainBackup {
	s.mu.Lock()
	defer s.mu.Unlock()
	copied := make([]backendrpc.BlobChange, len(s.changes[ws]))
	copy(copied, s.changes[ws])
	snap := s.snapshots[ws]
	snap.Blob = append([]byte(nil), snap.Blob...)
	return chainBackup{
		head:     s.head[ws],
		headHash: s.headHash[ws],
		changes:  copied,
		snap:     snap,
	}
}

func (s *chainMemServer) restore(ws string, b chainBackup) {
	s.mu.Lock()
	defer s.mu.Unlock()
	copied := make([]backendrpc.BlobChange, len(b.changes))
	copy(copied, b.changes)
	s.changes[ws] = copied
	idx := make(map[string]int, len(copied))
	for i, ch := range copied {
		idx[ch.ChangeID] = i
	}
	s.byChangeID[ws] = idx
	s.head[ws] = b.head
	s.headHash[ws] = b.headHash
	if b.snap.Found {
		snap := b.snap
		snap.Blob = append([]byte(nil), b.snap.Blob...)
		s.snapshots[ws] = snap
	} else {
		delete(s.snapshots, ws)
	}
}

func (s *chainMemServer) lookupHashLocked(ws string, seq int64) (string, bool) {
	if seq <= 0 {
		return "", false
	}
	for _, ch := range s.changes[ws] {
		if ch.Seq == seq {
			return ch.ChainHash, ch.ChainHash != ""
		}
	}
	if snap := s.snapshots[ws]; snap.Found && snap.CoversSeq == seq && snap.CoversHash != "" {
		return snap.CoversHash, true
	}
	if seq == s.head[ws] && s.headHash[ws] != "" {
		return s.headHash[ws], true
	}
	return "", false
}

func (s *chainMemServer) AppendChanges(_ context.Context, req backendrpc.AppendChangesRequest) (backendrpc.AppendChangesResponse, error) {
	if s.beforeAppend != nil {
		s.beforeAppend(req)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ws := req.Workspace
	if s.byChangeID[ws] == nil {
		s.byChangeID[ws] = map[string]int{}
	}
	curHead := s.head[ws]
	curHash := s.headHash[ws]
	stale := req.ExpectedHead != nil && *req.ExpectedHead != curHead
	if !s.legacyServer && !stale && req.ExpectedHead != nil && req.ExpectedHash != "" {
		stale = curHash != req.ExpectedHash
	}
	if !s.legacyServer && !stale && req.BaseSeq != nil && req.BaseHash != "" {
		if *req.BaseSeq > curHead {
			stale = true
		} else if *req.BaseSeq > 0 {
			h, ok := s.lookupHashLocked(ws, *req.BaseSeq)
			if !ok || h != req.BaseHash {
				stale = true
			}
		}
	}
	seqs := make([]int64, len(req.Changes))
	seqHashes := make([]string, len(req.Changes))
	for i, ch := range req.Changes {
		if idx, ok := s.byChangeID[ws][ch.ChangeID]; ok {
			existing := s.changes[ws][idx]
			seqs[i] = existing.Seq
			if !s.legacyServer {
				seqHashes[i] = existing.ChainHash
			}
			continue
		}
		if stale {
			return backendrpc.AppendChangesResponse{Stale: true}, nil
		}
		s.head[ws]++
		seq := s.head[ws]
		ch.Seq = seq
		ch.ChainHash = testChainHash(s.headHash[ws], seq, ch.ChangeID, ch.Blob)
		s.headHash[ws] = ch.ChainHash
		s.changes[ws] = append(s.changes[ws], ch)
		s.byChangeID[ws][ch.ChangeID] = len(s.changes[ws]) - 1
		seqs[i] = seq
		if !s.legacyServer {
			seqHashes[i] = ch.ChainHash
		}
	}
	if s.legacyServer {
		return backendrpc.AppendChangesResponse{Seqs: seqs}, nil
	}
	return backendrpc.AppendChangesResponse{
		Seqs:      seqs,
		Head:      s.head[ws],
		HeadHash:  s.headHash[ws],
		SeqHashes: seqHashes,
	}, nil
}

func (s *chainMemServer) ListChanges(_ context.Context, req backendrpc.ListChangesRequest) (backendrpc.ListChangesResponse, error) {
	s.mu.Lock()
	limit := req.Limit
	if limit <= 0 {
		limit = 250
	}
	var out []backendrpc.BlobChange
	for _, ch := range s.changes[req.Workspace] {
		if ch.Seq > req.Since {
			cp := ch
			if s.legacyServer {
				cp.ChainHash = ""
			}
			out = append(out, cp)
			if len(out) >= limit {
				break
			}
		}
	}
	resp := backendrpc.ListChangesResponse{Changes: out, Head: s.head[req.Workspace]}
	if !s.legacyServer {
		resp.HeadHash = s.headHash[req.Workspace]
		if req.Since > 0 {
			resp.SinceHash, _ = s.lookupHashLocked(req.Workspace, req.Since)
		}
	}
	fn := s.onList
	s.mu.Unlock()
	if fn != nil {
		return fn(req, resp), nil
	}
	return resp, nil
}

func (s *chainMemServer) PutSnapshot(_ context.Context, req backendrpc.PutSnapshotRequest) (backendrpc.PutSnapshotResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ws := req.Workspace
	cur := s.snapshots[ws]
	if req.CoversSeq <= cur.CoversSeq || req.CoversSeq > s.head[ws] {
		return backendrpc.PutSnapshotResponse{Accepted: false}, nil
	}
	h, _ := s.lookupHashLocked(ws, req.CoversSeq)
	s.snapshots[ws] = backendrpc.GetSnapshotResponse{
		Found:      true,
		CoversSeq:  req.CoversSeq,
		CoversHash: h,
		Blob:       append([]byte(nil), req.Blob...),
	}
	return backendrpc.PutSnapshotResponse{Accepted: true}, nil
}

func (s *chainMemServer) GetSnapshot(_ context.Context, req backendrpc.GetSnapshotRequest) (backendrpc.GetSnapshotResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	snap := s.snapshots[req.Workspace]
	if s.legacyServer {
		snap.CoversHash = ""
	}
	return snap, nil
}

func accountMap(t *testing.T, local *sqliteLocalAdapter) map[string]int64 {
	t.Helper()
	accs, err := local.db.ListAccounts()
	if err != nil {
		t.Fatal(err)
	}
	out := make(map[string]int64, len(accs))
	for _, a := range accs {
		out[a.ID] = a.OpeningBalance.Amount
	}
	return out
}

func addTestAccount(t *testing.T, local *sqliteLocalAdapter, eng *Engine, changeID, accID string, cents int64) {
	t.Helper()
	delta := captureDelta(t, local.db, func() {
		if err := local.db.PutAccount(domain.Account{
			ID: accID, Name: accID, Class: domain.ClassAsset, Type: domain.TypeChecking,
			Currency: "USD", OpeningBalance: money.New(cents, "USD"),
		}); err != nil {
			t.Fatal(err)
		}
	})
	if err := eng.EnqueueRecords(changeID, delta); err != nil {
		t.Fatal(err)
	}
}

func TestRandomMultiDeviceRestoresConvergeWithoutLoss(t *testing.T) {
	ctx := context.Background()
	for seed := uint64(1); seed <= 200; seed++ {
		rng := rand.New(rand.NewPCG(seed, 890))
		numDevs := 2 + rng.IntN(2) // 2 or 3 devices
		scope := conflictcheckpoint.Scope{ServerID: "srv-rand", AccountID: "acct-rand", WorkspaceID: fmt.Sprintf("ws-%d", seed)}
		srv := newChainMemServer()
		cipher := &fakeCipher{}

		type dev struct {
			id    string
			local *sqliteLocalAdapter
			state *memStateStore
			eng   *Engine
		}
		devs := make([]dev, numDevs)
		for i := range numDevs {
			id := fmt.Sprintf("dev-%d", i)
			local, state := newSQLiteLocalAdapter(t), newMemStateStore()
			if i == 0 {
				seedHousehold(t, local.db)
			}
			pageLimit := 1 + rng.IntN(3)
			eng, err := New(Config{
				Scope:            scope,
				DeviceID:         id,
				PageLimit:        pageLimit,
				SnapshotInterval: 4,
			}, srv, cipher, local, state)
			if err != nil {
				t.Fatalf("seed=%d: New(%s): %v", seed, id, err)
			}
			devs[i] = dev{id: id, local: local, state: state, eng: eng}
		}

		// Sync all devices to the initial household.
		want := accountMap(t, devs[0].local)
		for i := range numDevs {
			if err := devs[i].eng.SyncOnce(ctx); err != nil {
				t.Fatalf("seed=%d initial sync dev-%d: %v", seed, i, err)
			}
		}

		var backups []chainBackup
		backups = append(backups, srv.backup(scope.WorkspaceID))
		editSeq := 0
		steps := 12 + rng.IntN(10)
		restored := false

		syncAndResolve := func(d *dev) {
			if err := d.eng.SyncOnce(ctx); err != nil {
				t.Fatalf("seed=%d sync %s: %v", seed, d.id, err)
			}
			for tries := 0; tries < 5; tries++ {
				if d.eng.Status().Phase != syncstate.PhaseConflict {
					break
				}
				if _, err := d.eng.ResolveMerge(ctx, PreferLocal); err != nil {
					t.Fatalf("seed=%d ResolveMerge %s: %v", seed, d.id, err)
				}
			}
			if d.eng.Status().Phase != syncstate.PhaseSynced {
				t.Fatalf("seed=%d %s phase = %q, want PhaseSynced (%s)", seed, d.id, d.eng.Status().Phase, d.eng.Status().Message)
			}
		}

		for step := 0; step < steps; step++ {
			op := rng.IntN(10)
			switch {
			case op < 5: // edit on random device
				d := &devs[rng.IntN(numDevs)]
				editSeq++
				accID := fmt.Sprintf("acc-%d-%d", seed, editSeq)
				amt := int64(1000 + editSeq*100)
				want[accID] = amt
				addTestAccount(t, d.local, d.eng, fmt.Sprintf("chg-%d-%d", seed, editSeq), accID, amt)
			case op < 8: // sync random device (and resolve conflict if any)
				syncAndResolve(&devs[rng.IntN(numDevs)])
			case op == 8: // take backup
				backups = append(backups, srv.backup(scope.WorkspaceID))
			case op == 9 && !restored && len(backups) > 1: // restore an earlier backup
				b := backups[rng.IntN(len(backups)-1)]
				srv.restore(scope.WorkspaceID, b)
				restored = true
			}
		}

		// Final convergence: sync every device twice in random order so all devices
		// see every resolved snapshot from both sides.
		for round := 0; round < 2; round++ {
			order := rng.Perm(numDevs)
			for _, idx := range order {
				syncAndResolve(&devs[idx])
			}
		}
		for i := range numDevs {
			got := accountMap(t, devs[i].local)
			if !maps.Equal(got, want) {
				t.Fatalf("seed=%d (numDevs=%d restored=%v) dev-%d accounts = %v, want %v", seed, numDevs, restored, i, got, want)
			}
		}
	}
}

func TestChainHashCompatibilityAndEdgeCases(t *testing.T) {
	ctx := context.Background()

	t.Run("older server omitting hashes syncs cleanly and upgrades seamlessly", func(t *testing.T) {
		scope := conflictcheckpoint.Scope{ServerID: "srv-old", AccountID: "acct-1", WorkspaceID: "ws-old"}
		srv := newChainMemServer()
		srv.legacyServer = true
		localA, stateA := newSQLiteLocalAdapter(t), newMemStateStore()
		seedHousehold(t, localA.db)
		engA, err := New(Config{Scope: scope, DeviceID: "dev-a"}, srv, &fakeCipher{}, localA, stateA)
		if err != nil {
			t.Fatal(err)
		}
		if err := engA.SyncOnce(ctx); err != nil {
			t.Fatalf("initial sync against legacy server: %v", err)
		}
		cur, _ := stateA.LoadCursor(scope)
		if cur.AppliedSeq != 1 || cur.AppliedHash != "" {
			t.Fatalf("cursor on legacy server = (%d, %q), want (1, empty)", cur.AppliedSeq, cur.AppliedHash)
		}

		// Upgrade server: next clean sync at equal head backfills AppliedHash.
		srv.legacyServer = false
		if err := engA.SyncOnce(ctx); err != nil {
			t.Fatalf("sync after server upgrade: %v", err)
		}
		cur, _ = stateA.LoadCursor(scope)
		if cur.AppliedSeq != 1 || cur.AppliedHash == "" {
			t.Fatalf("cursor after server upgrade = (%d, %q), want non-empty hash", cur.AppliedSeq, cur.AppliedHash)
		}
	})

	t.Run("older client omitting base hash fields works against newer server", func(t *testing.T) {
		scope := conflictcheckpoint.Scope{ServerID: "srv-new", AccountID: "acct-1", WorkspaceID: "ws-old-client"}
		srv := newChainMemServer()
		resp, err := srv.AppendChanges(ctx, backendrpc.AppendChangesRequest{
			Workspace: scope.WorkspaceID,
			Changes:   []backendrpc.BlobChange{{ChangeID: "old-1", DeviceID: "old-dev", Blob: []byte("opaque")}},
		})
		if err != nil || resp.Stale || len(resp.Seqs) != 1 || resp.HeadHash == "" {
			t.Fatalf("legacy client append to new server = (%+v, %v)", resp, err)
		}
	})

	t.Run("restore between pull and push is caught by base hash guard", func(t *testing.T) {
		scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-between"}
		srv := newChainMemServer()
		localA, stateA := newSQLiteLocalAdapter(t), newMemStateStore()
		localB, stateB := newSQLiteLocalAdapter(t), newMemStateStore()
		seedHousehold(t, localA.db)
		engA, _ := New(Config{Scope: scope, DeviceID: "dev-a"}, srv, &fakeCipher{}, localA, stateA)
		engB, _ := New(Config{Scope: scope, DeviceID: "dev-b"}, srv, &fakeCipher{}, localB, stateB)

		if err := engA.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
		bkp := srv.backup(scope.WorkspaceID)
		addTestAccount(t, localA, engA, "c2", "acc-post", 2000)
		if err := engA.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
		if err := engB.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}

		// Queue an offline change on B; restore server right BEFORE B's AppendChanges runs,
		// and have another device write a diverging seq 2' on the restored server.
		localOther, stateOther := newSQLiteLocalAdapter(t), newMemStateStore()
		engOther, _ := New(Config{Scope: scope, DeviceID: "dev-other"}, srv, &fakeCipher{}, localOther, stateOther)
		addTestAccount(t, localB, engB, "c-wait", "acc-wait", 3000)
		fired := false
		srv.beforeAppend = func(req backendrpc.AppendChangesRequest) {
			if fired || req.Changes[0].ChangeID != "c-wait" {
				return
			}
			fired = true
			srv.restore(scope.WorkspaceID, bkp)
			if err := engOther.SyncOnce(ctx); err != nil {
				t.Errorf("engOther initial sync on restored server: %v", err)
			}
			addTestAccount(t, localOther, engOther, "c2-alt", "acc-alt", 4000)
			if err := engOther.SyncOnce(ctx); err != nil {
				t.Errorf("engOther push on restored server: %v", err)
			}
		}
		if err := engB.SyncOnce(ctx); err != nil {
			t.Fatalf("engB SyncOnce: %v", err)
		}
		if !fired {
			t.Fatal("beforeAppend hook did not fire")
		}
		if engB.Status().Phase != syncstate.PhaseConflict {
			t.Fatalf("engB phase = %q, want PhaseConflict when server restored between pull and push", engB.Status().Phase)
		}
	})

	t.Run("restore mid-pagination triggers rollback conflict without applying partial log", func(t *testing.T) {
		scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-midpage"}
		srv := newChainMemServer()
		localA, stateA := newSQLiteLocalAdapter(t), newMemStateStore()
		localB, stateB := newSQLiteLocalAdapter(t), newMemStateStore()
		seedHousehold(t, localA.db)
		engA, _ := New(Config{Scope: scope, DeviceID: "dev-a", SnapshotInterval: 100}, srv, &fakeCipher{}, localA, stateA)
		engB, _ := New(Config{Scope: scope, DeviceID: "dev-b", PageLimit: 1, SnapshotInterval: 100}, srv, &fakeCipher{}, localB, stateB)

		if err := engA.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
		if err := engB.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
		addTestAccount(t, localA, engA, "c2", "acc-2", 2000)
		if err := engA.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
		addTestAccount(t, localA, engA, "c3", "acc-3", 3000)
		if err := engA.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}

		// Corrupt sinceHash once on the second page to simulate a restore between page 1 (seq 2) and page 2 (seq 3).
		var midPageFired bool
		srv.onList = func(req backendrpc.ListChangesRequest, resp backendrpc.ListChangesResponse) backendrpc.ListChangesResponse {
			if !midPageFired && req.Since == 2 {
				midPageFired = true
				resp.SinceHash = "diverged-mid-pagination"
			}
			return resp
		}
		if err := engB.SyncOnce(ctx); err != nil {
			t.Fatalf("engB SyncOnce mid-page: %v", err)
		}
		if engB.Status().Phase != syncstate.PhaseConflict {
			t.Fatalf("engB phase = %q, want PhaseConflict on mid-pagination hash mismatch", engB.Status().Phase)
		}
		if _, exists := accountMap(t, localB)["acc-2"]; exists {
			t.Fatal("partial page 1 account was applied despite mid-pagination mismatch")
		}
	})

	t.Run("ResolveUseServer on exact-head caught-up restore updates AppliedHash", func(t *testing.T) {
		scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-use-srv"}
		srv := newChainMemServer()
		localA, stateA := newSQLiteLocalAdapter(t), newMemStateStore()
		localB, stateB := newSQLiteLocalAdapter(t), newMemStateStore()
		seedHousehold(t, localA.db)
		engA, _ := New(Config{Scope: scope, DeviceID: "dev-a"}, srv, &fakeCipher{}, localA, stateA)
		engB, _ := New(Config{Scope: scope, DeviceID: "dev-b"}, srv, &fakeCipher{}, localB, stateB)

		if err := engA.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
		bkp := srv.backup(scope.WorkspaceID)
		addTestAccount(t, localA, engA, "c2", "acc-post", 2000)
		if err := engA.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
		if err := engB.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}

		srv.restore(scope.WorkspaceID, bkp)
		localOther, stateOther := newSQLiteLocalAdapter(t), newMemStateStore()
		engOther, _ := New(Config{Scope: scope, DeviceID: "dev-other"}, srv, &fakeCipher{}, localOther, stateOther)
		if err := engOther.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
		addTestAccount(t, localOther, engOther, "c2-other", "acc-other", 5000)
		if err := engOther.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
		wantHash := srv.headHash[scope.WorkspaceID]

		if err := engB.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
		if engB.Status().Phase != syncstate.PhaseConflict {
			t.Fatalf("engB phase = %q, want PhaseConflict", engB.Status().Phase)
		}
		if err := engB.ResolveUseServer(ctx); err != nil {
			t.Fatalf("ResolveUseServer: %v", err)
		}
		curB, _ := stateB.LoadCursor(scope)
		if curB.AppliedSeq != 2 || curB.AppliedHash != wantHash {
			t.Fatalf("curB after ResolveUseServer = (%d, %q), want (2, %q)", curB.AppliedSeq, curB.AppliedHash, wantHash)
		}
		// Subsequent sync must be cleanly Synced (no false conflict).
		if err := engB.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
		if engB.Status().Phase != syncstate.PhaseSynced {
			t.Fatalf("engB phase after follow-up sync = %q, want PhaseSynced", engB.Status().Phase)
		}
	})

	t.Run("old conflict without ServerHeadHash resolves and backfills AppliedHash", func(t *testing.T) {
		scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-old-conflict"}
		srv := newChainMemServer()
		localA, stateA := newSQLiteLocalAdapter(t), newMemStateStore()
		seedHousehold(t, localA.db)
		engA, _ := New(Config{Scope: scope, DeviceID: "dev-a"}, srv, &fakeCipher{}, localA, stateA)
		if err := engA.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
		serverJSON, err := localA.ExportRedactedJSON()
		if err != nil {
			t.Fatal(err)
		}
		// Inject a legacy conflict record missing ServerHeadHash.
		if err := stateA.SaveConflict(StoredConflict{
			Checkpoint: conflictcheckpoint.Checkpoint{
				ID:    "legacy-cp",
				Scope: scope,
				State: conflictcheckpoint.StateKept,
			},
			LocalJSON:      serverJSON,
			ServerJSON:     serverJSON,
			ServerHeadSeq:  1,
			ServerHeadHash: "",
			RequiresReview: true,
		}); err != nil {
			t.Fatal(err)
		}
		if err := engA.ResolveUseServer(ctx); err != nil {
			t.Fatalf("ResolveUseServer legacy conflict: %v", err)
		}
		if err := engA.SyncOnce(ctx); err != nil {
			t.Fatalf("follow-up SyncOnce: %v", err)
		}
		cur, _ := stateA.LoadCursor(scope)
		if cur.AppliedHash != srv.headHash[scope.WorkspaceID] {
			t.Fatalf("cur.AppliedHash = %q, want %q", cur.AppliedHash, srv.headHash[scope.WorkspaceID])
		}
		if engA.Status().Phase != syncstate.PhaseSynced {
			t.Fatalf("phase = %q, want PhaseSynced", engA.Status().Phase)
		}
	})

	t.Run("SinceHashUnknown falls back to sequence check and takes snapshot cleanly", func(t *testing.T) {
		scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-unknown-hash"}
		srv := newChainMemServer()
		localA, stateA := newSQLiteLocalAdapter(t), newMemStateStore()
		localB, stateB := newSQLiteLocalAdapter(t), newMemStateStore()
		seedHousehold(t, localA.db)
		engA, _ := New(Config{Scope: scope, DeviceID: "dev-a", SnapshotInterval: 1}, srv, &fakeCipher{}, localA, stateA)
		engB, _ := New(Config{Scope: scope, DeviceID: "dev-b", SnapshotInterval: 1}, srv, &fakeCipher{}, localB, stateB)

		if err := engA.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
		if err := engB.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
		// Advance A and prune seq 1 from memory without leaving a hash (simulating pre-v24 prune).
		addTestAccount(t, localA, engA, "c2", "acc-2", 2000)
		if err := engA.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
		addTestAccount(t, localA, engA, "c3", "acc-3", 3000)
		if err := engA.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
		srv.changes[scope.WorkspaceID] = srv.changes[scope.WorkspaceID][2:] // keep seq 3 only
		srv.onList = func(req backendrpc.ListChangesRequest, resp backendrpc.ListChangesResponse) backendrpc.ListChangesResponse {
			if req.Since == 1 {
				resp.SinceHash = ""
				resp.SinceHashUnknown = true
			}
			return resp
		}
		if err := engB.SyncOnce(ctx); err != nil {
			t.Fatalf("engB SyncOnce with SinceHashUnknown: %v", err)
		}
		if engB.Status().Phase != syncstate.PhaseSynced {
			t.Fatalf("engB phase = %q, want PhaseSynced (must not falsely conflict on pre-v24 pruned hash)", engB.Status().Phase)
		}
		got := accountMap(t, localB)
		if got["acc-2"] != 2000 || got["acc-3"] != 3000 {
			t.Fatalf("engB accounts = %v, missing acc-2 or acc-3", got)
		}
	})
}
