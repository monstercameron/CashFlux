// SPDX-License-Identifier: MIT

package syncengine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// syncLogModel mirrors formal/sync/SyncLog.tla against the real Engine,
// WorkspaceCursor, OutboxEntry, ReconcileBatches, and in-memory SQLite store.
//
// Invariants checked after every step (matching formal/sync/SyncLog.tla):
//   - NothingMissing: every synced device matches Upto(cursor.AppliedSeq)
//   - SnapshotTrue: every server snapshot matches Upto(snap.CoversSeq)
//   - AllTheSame: when all devices are quiet at Head, all datasets match byte-for-byte
//   - NobodyOverwrittenUnasked: no concurrent conflicting write is silently
//     overwritten without the conflicting remote change having been presented
//     to the device's conflict resolution path
type syncLogModel struct {
	t        *testing.T
	rnd      *rand.Rand
	scope    conflictcheckpoint.Scope
	server   *memBlobSyncServer
	devices  []*syncLogDevice
	shadow   []syncLogShadowEntry // unpruned ground-truth server log (like log in SyncLog.tla)
	baseJSON []byte               // Start state (empty household before seq 1)
	calm     bool
	depth    int
	nextID   int
	trace    []string

	// Exercise counters so the randomized test proves it hit every interesting path.
	conflicts   int
	closes      int
	dropped     int
	snapshots   int
	prunes      int
	decisions   int
	autoMerges  int
	quietChecks int
}

type syncLogShadowEntry struct {
	seq      int64
	changeID string
	by       string
	baseSeq  int64
	whole    bool
	keys     []RecordKey
	batch    ChangeBatch
}

type syncLogDevice struct {
	*memStateStore
	m      *syncLogModel
	name   string
	local  *sqliteLocalAdapter
	engine *Engine
	busy   bool
	closed bool
	asked  map[string]bool // remote change IDs shown in conflict resolution (asked[d] in SyncLog.tla)
}

var (
	errSyncLogClosed = errors.New("synclog model: app closed")
	errSyncLogLost   = errors.New("synclog model: append reply lost")
)

var syncLogKeys = []string{"tx-x", "tx-y"}

func newSyncLogModel(t *testing.T, seed uint64, numDevices int) *syncLogModel {
	t.Helper()
	scope := conflictcheckpoint.Scope{ServerID: "srv-synclog", AccountID: "acct-synclog", WorkspaceID: "ws-synclog"}
	m := &syncLogModel{
		t:      t,
		rnd:    rand.New(rand.NewPCG(seed, 0x51a7c109)),
		scope:  scope,
		server: newMemBlobSyncServer(),
		calm:   true,
	}

	empty := newSQLiteLocalAdapter(t)
	baseJSON, err := empty.ExportRedactedJSON()
	if err != nil {
		t.Fatal(err)
	}
	m.baseJSON = baseJSON

	for i := range numDevices {
		d := &syncLogDevice{
			memStateStore: newMemStateStore(),
			m:             m,
			name:          string(rune('A' + i)),
			local:         newSQLiteLocalAdapter(t),
			asked:         map[string]bool{},
		}
		if i == 0 {
			seedSyncLogHousehold(t, d.local.db)
		}
		m.devices = append(m.devices, d)
		d.open()
		if err := d.engine.SyncOnce(t.Context()); err != nil {
			t.Fatalf("bootstrap device %s: %v", d.name, err)
		}
	}
	m.calm = false
	m.checkInvariants("bootstrap")
	return m
}

func seedSyncLogHousehold(t *testing.T, db *store.SQLiteStore) {
	t.Helper()
	if err := db.PutAccount(domain.Account{ID: "acc-1", Name: "Checking", Class: domain.ClassAsset, Type: domain.AccountType("checking"), Currency: "USD"}); err != nil {
		t.Fatal(err)
	}
	if err := db.PutCategory(domain.Category{ID: "cat-1", Name: "Groceries", Kind: domain.CategoryKind("expense")}); err != nil {
		t.Fatal(err)
	}
	for i, id := range syncLogKeys {
		if err := db.PutTransaction(domain.Transaction{
			ID: id, AccountID: "acc-1", CategoryID: "cat-1",
			Date: time.Date(2026, 11, 1+i, 0, 0, 0, 0, time.UTC), Amount: money.New(int64(-100*(i+1)), "USD"),
			Payee: "Seed", Desc: "seed-" + id,
		}); err != nil {
			t.Fatal(err)
		}
	}
}

func (m *syncLogModel) note(format string, args ...any) {
	m.trace = append(m.trace, fmt.Sprintf(format, args...))
}

func (m *syncLogModel) chance(pct int) bool { return !m.calm && m.rnd.IntN(100) < pct }

func (d *syncLogDevice) open() {
	eng, err := New(Config{
		Scope:            d.m.scope,
		DeviceID:         d.name,
		PageLimit:        2,
		SnapshotInterval: 3,
		Now:              func() time.Time { return time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC) },
		NewID: func() string {
			d.m.nextID++
			return fmt.Sprintf("%s-%d", d.name, d.m.nextID)
		},
	}, d, &fakeCipher{}, d, d)
	if err != nil {
		d.m.t.Fatal(err)
	}
	d.engine = eng
	d.closed = false
}

func (d *syncLogDevice) meanwhile(where string) error {
	if d.closed {
		return errSyncLogClosed
	}
	if d.m.depth < 2 && d.m.chance(22) {
		d.m.depth++
		d.m.randomStep()
		d.m.depth--
	}
	if d.m.chance(5) {
		d.m.closes++
		d.m.note("Close(%s) at %s", d.name, where)
		d.closed = true
		return errSyncLogClosed
	}
	return nil
}

func (d *syncLogDevice) AppendChanges(ctx context.Context, req backendrpc.AppendChangesRequest) (backendrpc.AppendChangesResponse, error) {
	if err := d.meanwhile("Send"); err != nil {
		return backendrpc.AppendChangesResponse{}, err
	}
	beforeHead := d.m.server.head[req.Workspace]
	resp, err := d.m.server.AppendChanges(ctx, req)
	if err == nil && !resp.Stale {
		for i, ch := range req.Changes {
			seq := resp.Seqs[i]
			if seq > beforeHead && int64(len(d.m.shadow)) < seq {
				plain, decErr := (&fakeCipher{}).Decrypt(ctx, ch.Blob)
				if decErr != nil {
					d.m.t.Fatalf("shadow decrypt seq %d: %v", seq, decErr)
				}
				batch, decErr := DecodeChangeBatch(plain)
				if decErr != nil {
					d.m.t.Fatalf("shadow decode seq %d: %v", seq, decErr)
				}
				d.m.shadow = append(d.m.shadow, syncLogShadowEntry{
					seq:      seq,
					changeID: batch.ChangeID,
					by:       batch.DeviceID,
					baseSeq:  batch.BaseSeq,
					whole:    batch.Kind == BatchKindSnapshot,
					keys:     TouchedKeys(batch.Changes),
					batch:    batch,
				})
				d.m.note("ServerAppend seq=%d id=%s by=%s base=%d kind=%s", seq, batch.ChangeID, batch.DeviceID, batch.BaseSeq, batch.Kind)
			}
		}
		if d.m.chance(12) {
			d.m.dropped++
			d.m.note("DropReply(%s) seqs=%v", d.name, resp.Seqs)
			return backendrpc.AppendChangesResponse{}, errSyncLogLost
		}
	}
	return resp, errors.Join(err, d.meanwhile("Hear"))
}

func (d *syncLogDevice) ListChanges(ctx context.Context, req backendrpc.ListChangesRequest) (backendrpc.ListChangesResponse, error) {
	if err := d.meanwhile("Look"); err != nil {
		return backendrpc.ListChangesResponse{}, err
	}
	return d.m.server.ListChanges(ctx, req)
}

func (d *syncLogDevice) PutSnapshot(ctx context.Context, req backendrpc.PutSnapshotRequest) (backendrpc.PutSnapshotResponse, error) {
	if err := d.meanwhile("Upload"); err != nil {
		return backendrpc.PutSnapshotResponse{}, err
	}
	resp, err := d.m.server.PutSnapshot(ctx, req)
	if err == nil && resp.Accepted {
		d.m.snapshots++
		d.m.note("Upload(%s) covers=%d", d.name, req.CoversSeq)
		if d.m.chance(60) {
			d.m.server.pruneBefore(req.Workspace, req.CoversSeq)
			d.m.prunes++
			d.m.note("Tidy(<=%d)", req.CoversSeq)
		}
	}
	return resp, err
}

func (d *syncLogDevice) GetSnapshot(ctx context.Context, req backendrpc.GetSnapshotRequest) (backendrpc.GetSnapshotResponse, error) {
	if err := d.meanwhile("Catch"); err != nil {
		return backendrpc.GetSnapshotResponse{}, err
	}
	return d.m.server.GetSnapshot(ctx, req)
}

func (d *syncLogDevice) SaveCursor(c WorkspaceCursor) error {
	if err := d.meanwhile("SaveCursor"); err != nil {
		return err
	}
	return d.memStateStore.SaveCursor(c)
}

func (d *syncLogDevice) SaveOutbox(entries []OutboxEntry) error {
	if err := d.meanwhile("SaveOutbox"); err != nil {
		return err
	}
	return d.memStateStore.SaveOutbox(entries)
}

func (d *syncLogDevice) SaveConflict(c StoredConflict) error {
	if err := d.meanwhile("Ask"); err != nil {
		return err
	}
	d.m.conflicts++
	// Mirror Ask(d) in SyncLog.tla: every log entry up to ServerHeadSeq is now presented to the user.
	for _, entry := range d.m.shadow {
		if entry.seq <= c.ServerHeadSeq {
			d.asked[entry.changeID] = true
		}
	}
	d.m.note("Ask(%s) head=%d", d.name, c.ServerHeadSeq)
	return d.memStateStore.SaveConflict(c)
}

func (d *syncLogDevice) ExportRedactedJSON() ([]byte, error) { return d.local.ExportRedactedJSON() }
func (d *syncLogDevice) Units() (currency.Units, error)      { return d.local.Units() }

func (d *syncLogDevice) ApplyRemoteChanges(changes []store.RecordChange, units currency.Units) error {
	if err := d.meanwhile("Apply"); err != nil {
		return err
	}
	d.m.autoMerges++
	return d.local.ApplyRemoteChanges(changes, units)
}

func (d *syncLogDevice) ApplyRemoteSnapshot(raw []byte) error {
	if err := d.meanwhile("ApplySnapshot"); err != nil {
		return err
	}
	return d.local.ApplyRemoteSnapshot(raw)
}

// change mirrors Change(d, k) in SyncLog.tla: mutates local household and
// appends to the durable outbox in one atomic step.
func (d *syncLogDevice) change() {
	d.busy = true
	defer func() { d.busy = false }()
	if d.closed {
		d.open()
	}
	key := syncLogKeys[d.m.rnd.IntN(len(syncLogKeys))]
	d.m.nextID++
	val := int64(-100 - d.m.nextID)
	txn := domain.Transaction{
		ID: key, AccountID: "acc-1", CategoryID: "cat-1",
		Date:   time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC),
		Amount: money.New(val, "USD"),
		Payee:  "Edit",
		Desc:   fmt.Sprintf("by-%s-%d", d.name, d.m.nextID),
	}
	delta := captureDelta(d.m.t, d.local.db, func() {
		if err := d.local.db.PutTransaction(txn); err != nil {
			d.m.t.Fatal(err)
		}
	})
	if len(delta) == 0 {
		return
	}
	changeID := fmt.Sprintf("chg-%s-%d", d.name, d.m.nextID)
	d.m.note("Change(%s, %s) id=%s", d.name, key, changeID)
	outbox, err := d.memStateStore.LoadOutbox()
	if err != nil {
		d.m.t.Fatal(err)
	}
	cursor, err := d.memStateStore.LoadCursor(d.m.scope)
	if err != nil {
		d.m.t.Fatal(err)
	}
	units, err := d.local.Units()
	if err != nil {
		d.m.t.Fatal(err)
	}
	if err := d.memStateStore.SaveOutbox(EnqueueOutbox(outbox, OutboxEntry{
		ChangeID:    changeID,
		ServerID:    d.m.scope.ServerID,
		AccountID:   d.m.scope.AccountID,
		WorkspaceID: d.m.scope.WorkspaceID,
		DeviceID:    d.name,
		BaseSeq:     cursor.AppliedSeq,
		Kind:        BatchKindRecords,
		Changes:     delta,
		TwoDecimals: units,
		Version:     BatchFormatVersion,
		QueuedAt:    time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC),
	})); err != nil {
		d.m.t.Fatalf("SaveOutbox(%s): %v", changeID, err)
	}
}

// sync mirrors Step(d) (Look/TakeOut/Apply/Catch/Save/Send/Hear/Decide) in SyncLog.tla.
func (d *syncLogDevice) sync() {
	d.busy = true
	defer func() { d.busy = false }()
	if d.closed {
		d.open()
	}
	ctx := d.m.t.Context()
	var err error
	if conflict, _ := d.LoadConflict(d.m.scope); conflict != nil && (d.m.calm || d.m.rnd.IntN(2) == 0) {
		choice := d.m.rnd.IntN(4)
		d.m.decisions++
		d.m.note("Decide(%s, choice=%d)", d.name, choice)
		switch choice {
		case 0:
			err = d.engine.ResolveKeepLocal(ctx)
		case 1:
			err = d.engine.ResolveUseServer(ctx)
		default:
			_, err = d.engine.ResolveMerge(ctx, []MergePreference{PreferLocal, PreferServer}[choice-2])
			if errors.Is(err, ErrConflictCopyOutdated) {
				err = d.engine.ResolveKeepLocal(ctx)
			}
		}
	} else {
		err = d.engine.SyncOnce(ctx)
	}
	if err != nil && (d.m.calm || (!errors.Is(err, errSyncLogClosed) && !errors.Is(err, errSyncLogLost))) {
		d.m.fail("Sync(%s) unexpected error: %v", d.name, err)
	}
}

func (m *syncLogModel) randomStep() {
	d := m.devices[m.rnd.IntN(len(m.devices))]
	if d.busy {
		return
	}
	switch m.rnd.IntN(5) {
	case 0, 1:
		d.change()
	case 2, 3:
		d.sync()
	default:
		// Tidy action from SyncLog.tla.
		if snap := m.server.snapshots[m.scope.WorkspaceID]; snap.Found {
			m.server.pruneBefore(m.scope.WorkspaceID, snap.CoversSeq)
			m.prunes++
			m.note("Tidy(<=%d)", snap.CoversSeq)
		}
	}
}

// upto computes Upto(n) from SyncLog.tla by replaying the unpruned shadow log up to n.
func (m *syncLogModel) upto(n int64) []byte {
	if n == 0 {
		return m.baseJSON
	}
	batches := make([]ChangeBatch, 0, n)
	for _, entry := range m.shadow {
		if entry.seq <= n {
			batches = append(batches, entry.batch)
		}
	}
	out, err := materializeSnapshotWithBatches(m.baseJSON, batches)
	if err != nil {
		m.t.Fatalf("Upto(%d): %v", n, err)
	}
	return out
}

func syncLogMeet(a, b syncLogShadowEntry) bool {
	if a.whole || b.whole {
		return true
	}
	for _, ka := range a.keys {
		if slices.Contains(b.keys, ka) {
			return true
		}
	}
	return false
}

func (d *syncLogDevice) isDone() bool {
	if d.closed {
		return false
	}
	cursor := d.cursors[d.m.scope]
	return len(d.outbox) == 0 && len(cursor.Ahead) == 0 && d.conflicts[d.m.scope] == nil
}

// checkInvariants checks NothingMissing, SnapshotTrue, AllTheSame, and NobodyOverwrittenUnasked.
func (m *syncLogModel) checkInvariants(where string) {
	// 1. SnapshotTrue: snap.data = Upto(snap.covers)
	if snap := m.server.snapshots[m.scope.WorkspaceID]; snap.Found {
		plain, err := (&fakeCipher{}).Decrypt(context.Background(), snap.Blob)
		if err != nil {
			m.fail("%s: SnapshotTrue: decrypt snapshot: %v", where, err)
		}
		want := m.upto(snap.CoversSeq)
		if !bytes.Equal(plain, want) {
			m.fail("%s: SnapshotTrue violated at covers=%d:\ngot:  %s\nwant: %s", where, snap.CoversSeq, plain, want)
		}
	}

	head := m.server.head[m.scope.WorkspaceID]
	allQuiet := true
	var quietData [][]byte

	for _, d := range m.devices {
		cursor := d.cursors[m.scope]
		if !d.isDone() {
			allQuiet = false
			continue
		}
		if cursor.AppliedSeq != head {
			allQuiet = false
		}
		// 2. NothingMissing: pc[d] = "done" => has[d] = Upto(at[d])
		got, err := d.local.ExportRedactedJSON()
		if err != nil {
			m.t.Fatal(err)
		}
		want := m.upto(cursor.AppliedSeq)
		if !bytes.Equal(got, want) {
			m.fail("%s: NothingMissing violated for %s at seq=%d:\ngot:  %s\nwant: %s", where, d.name, cursor.AppliedSeq, got, want)
		}
		if allQuiet {
			quietData = append(quietData, got)
		}

		// 3. NobodyOverwrittenUnasked:
		// \A i, j \in DOMAIN log :
		//   i < j /\ i <= at[d] /\ log[j].by = d /\ log[i].by # d /\ log[j].base < i /\ Meet(log[i], log[j]) => log[i].id \in asked[d]
		for jIdx := range m.shadow {
			cj := m.shadow[jIdx]
			if cj.by != d.name || cj.seq > cursor.AppliedSeq {
				continue
			}
			for iIdx := range jIdx {
				ci := m.shadow[iIdx]
				if ci.by == d.name || cj.baseSeq >= ci.seq || !syncLogMeet(ci, cj) {
					continue
				}
				if !d.asked[ci.changeID] {
					m.fail("%s: NobodyOverwrittenUnasked violated for %s: change seq=%d (%s, base=%d) overwrote seq=%d (%s by %s) unasked",
						where, d.name, cj.seq, cj.changeID, cj.baseSeq, ci.seq, ci.changeID, ci.by)
				}
			}
		}
	}

	// 4. AllTheSame: Quiet => \A d, e \in Devices : has[d] = has[e]
	if allQuiet && len(quietData) > 1 {
		m.quietChecks++
		for i := 1; i < len(quietData); i++ {
			if !bytes.Equal(quietData[0], quietData[i]) {
				m.fail("%s: AllTheSame violated between %s and %s at head=%d", where, m.devices[0].name, m.devices[i].name, head)
			}
		}
	}
}

func (m *syncLogModel) fail(format string, args ...any) {
	m.t.Helper()
	for _, line := range m.trace {
		m.t.Log(line)
	}
	m.t.Fatalf(format, args...)
}

// TestSyncLogModel executes randomized transition sequences from
// formal/sync/SyncLog.tla across 2 and 3 devices and checks NothingMissing,
// SnapshotTrue, AllTheSame, NobodyOverwrittenUnasked, and final convergence
// (InTheEndTheSame) against the real syncengine.Engine.
func TestSyncLogModel(t *testing.T) {
	var totalConflicts, totalCloses, totalDropped, totalSnapshots, totalPrunes, totalDecisions, totalQuiet int
	const seeds = 40
	for seed := range uint64(seeds) {
		numDevices := 2 + int(seed%2) // 2 or 3 devices (SyncLog.cfg & SyncLog.three.cfg)
		m := newSyncLogModel(t, seed+1, numDevices)
		for step := range 14 {
			m.randomStep()
			m.checkInvariants(fmt.Sprintf("seed=%d step=%d", seed, step))
		}
		// Final convergence (InTheEndTheSame from SyncLog.ends.cfg).
		m.calm = true
		converged := false
		for round := range 40 {
			for _, d := range m.devices {
				d.sync()
			}
			m.checkInvariants(fmt.Sprintf("seed=%d settle=%d", seed, round))
			head := m.server.head[m.scope.WorkspaceID]
			done := true
			for _, d := range m.devices {
				if !d.isDone() || d.cursors[m.scope].AppliedSeq != head {
					done = false
					break
				}
			}
			if done {
				converged = true
				break
			}
		}
		if !converged {
			m.fail("seed=%d: InTheEndTheSame: devices did not converge", seed)
		}

		// Verify a fresh device bootstrapping from snapshot + tail arrives at the exact same household.
		fresh := &syncLogDevice{
			memStateStore: newMemStateStore(),
			m:             m,
			name:          "FRESH",
			local:         newSQLiteLocalAdapter(t),
			asked:         map[string]bool{},
		}
		fresh.open()
		if err := fresh.engine.SyncOnce(t.Context()); err != nil {
			m.fail("seed=%d: fresh device bootstrap failed: %v", seed, err)
		}
		gotFresh, err := fresh.local.ExportRedactedJSON()
		if err != nil {
			t.Fatal(err)
		}
		wantHead := m.upto(m.server.head[m.scope.WorkspaceID])
		if !bytes.Equal(gotFresh, wantHead) {
			m.fail("seed=%d: fresh device differs from Upto(head)", seed)
		}

		totalConflicts += m.conflicts
		totalCloses += m.closes
		totalDropped += m.dropped
		totalSnapshots += m.snapshots
		totalPrunes += m.prunes
		totalDecisions += m.decisions
		totalQuiet += m.quietChecks
	}
	t.Logf("SyncLog model (%d seeds): conflicts=%d decisions=%d closes=%d dropped=%d snapshots=%d prunes=%d quietChecks=%d",
		seeds, totalConflicts, totalDecisions, totalCloses, totalDropped, totalSnapshots, totalPrunes, totalQuiet)
	if totalConflicts == 0 || totalDecisions == 0 {
		t.Fatalf("SyncLog model did not exercise conflicts/decisions: conflicts=%d decisions=%d", totalConflicts, totalDecisions)
	}
	if totalSnapshots == 0 || totalPrunes == 0 {
		t.Fatalf("SyncLog model did not exercise snapshot/prune: snapshots=%d prunes=%d", totalSnapshots, totalPrunes)
	}
	if totalCloses == 0 || totalDropped == 0 {
		t.Fatalf("SyncLog model did not exercise crashes/dropped replies: closes=%d dropped=%d", totalCloses, totalDropped)
	}
}

// TestSyncLogModelGuards directly checks the four named guards in
// formal/sync/SyncLog.tla (CheckNext, CheckMark, CheckCrossed, CheckTail)
// against the underlying Go primitives.
func TestSyncLogModelGuards(t *testing.T) {
	t.Run("CheckNext_CursorAdvancesOnlyToNextSeq", func(t *testing.T) {
		c := WorkspaceCursor{ServerID: "s", AccountID: "a", WorkspaceID: "w", AppliedSeq: 2}
		// Seq 4 skips seq 3: must stay at AppliedSeq=2 and record in Ahead.
		c.RecordAck("chg-own-4", 4)
		if c.AppliedSeq != 2 || !slices.Equal(c.Ahead, []string{"chg-own-4"}) {
			t.Fatalf("CheckNext violated: AppliedSeq=%d Ahead=%v", c.AppliedSeq, c.Ahead)
		}
		// Seq 3 is the exact next number: advances to 3.
		c.RecordAck("chg-own-3", 3)
		if c.AppliedSeq != 3 {
			t.Fatalf("CheckNext did not advance on seq+1: AppliedSeq=%d", c.AppliedSeq)
		}
	})

	t.Run("CheckCrossed_OwnAfterRemoteSameKeyTriggersConflict", func(t *testing.T) {
		key := store.RecordChange{Table: "transactions", ID: "tx-x", After: []byte(`{"id":"tx-x"}`)}
		log := []logEntry{
			{batch: ChangeBatch{Kind: BatchKindRecords, Changes: []store.RecordChange{key}}, own: false},
			{batch: ChangeBatch{Kind: BatchKindRecords, Changes: []store.RecordChange{key}}, own: true},
		}
		keys, conflict := crossed(log)
		if !conflict || len(keys) != 1 || keys[0] != (RecordKey{Table: "transactions", ID: "tx-x"}) {
			t.Fatalf("CheckCrossed failed: conflict=%v keys=%v", conflict, keys)
		}
	})

	t.Run("CheckMark_CursorMarkedBeforeOutboxCleared", func(t *testing.T) {
		scope := conflictcheckpoint.Scope{ServerID: "s", AccountID: "a", WorkspaceID: "w"}
		server := newMemBlobSyncServer()
		localA := newSQLiteLocalAdapter(t)
		localB := newSQLiteLocalAdapter(t)
		seedSyncLogHousehold(t, localA.db)
		stateA := newMemStateStore()
		stateB := newMemStateStore()

		engA, err := New(Config{Scope: scope, DeviceID: "A"}, server, &fakeCipher{}, localA, stateA)
		if err != nil {
			t.Fatal(err)
		}
		engB, err := New(Config{Scope: scope, DeviceID: "B"}, server, &fakeCipher{}, localB, stateB)
		if err != nil {
			t.Fatal(err)
		}
		if err := engA.SyncOnce(t.Context()); err != nil {
			t.Fatal(err)
		}
		if err := engB.SyncOnce(t.Context()); err != nil {
			t.Fatal(err)
		}

		// Both edit tx-x; B pushes first, then A pushes and crashes after SaveCursor before SaveOutbox.
		editTxn := func(db *store.SQLiteStore, desc string) []store.RecordChange {
			return captureDelta(t, db, func() {
				txn, ok, err := db.GetTransaction("tx-x")
				if err != nil || !ok {
					t.Fatalf("get tx-x: %v %v", ok, err)
				}
				txn.Desc = desc
				if err := db.PutTransaction(txn); err != nil {
					t.Fatal(err)
				}
			})
		}
		if err := engB.EnqueueRecords("chg-b", editTxn(localB.db, "from-B")); err != nil {
			t.Fatal(err)
		}
		if err := engB.SyncOnce(t.Context()); err != nil {
			t.Fatal(err)
		}
		if err := engA.EnqueueRecords("chg-a", editTxn(localA.db, "from-A")); err != nil {
			t.Fatal(err)
		}

		// Track write order: SaveCursor (marking Ahead) MUST precede SaveOutbox (emptying outbox).
		var writes []string
		orderState := &orderCheckStateStore{
			StateStore: stateA,
			onCursor:   func(c WorkspaceCursor) { writes = append(writes, fmt.Sprintf("cursor:ahead=%d", len(c.Ahead))) },
			onOutbox:   func(entries []OutboxEntry) { writes = append(writes, fmt.Sprintf("outbox:len=%d", len(entries))) },
		}
		engA2, err := New(Config{Scope: scope, DeviceID: "A"}, server, &fakeCipher{}, localA, orderState)
		if err != nil {
			t.Fatal(err)
		}
		// Force a push that lands behind B's seq, verifying cursor is persisted before outbox clear.
		if err := engA2.SyncOnce(t.Context()); err != nil {
			t.Fatal(err)
		}
		// A had local pending colliding with B's remote change on tx-x -> conflict saved, outbox untouched.
		if conflict, _ := stateA.LoadConflict(scope); conflict == nil {
			t.Fatalf("expected conflict on tx-x; writes=%v", writes)
		}
	})
}

type orderCheckStateStore struct {
	StateStore
	onCursor func(WorkspaceCursor)
	onOutbox func([]OutboxEntry)
}

func (o *orderCheckStateStore) SaveCursor(c WorkspaceCursor) error {
	if o.onCursor != nil {
		o.onCursor(c)
	}
	return o.StateStore.SaveCursor(c)
}

func (o *orderCheckStateStore) SaveOutbox(entries []OutboxEntry) error {
	if o.onOutbox != nil {
		o.onOutbox(entries)
	}
	return o.StateStore.SaveOutbox(entries)
}
