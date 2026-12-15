// SPDX-License-Identifier: MIT

// Adapted from emachado9202/CashFlux@c8666dbd (issue #283).
package syncengine

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/syncstate"
)

// appDevice builds an engine configured the way the web client configures it:
// durable conflict preservation is on, and the device counts as an
// established client once it has committed a dataset.
type appDevice struct {
	engine    *Engine
	local     *sqliteLocalAdapter
	state     *memStateStore
	preserved int
	hasData   bool
}

func newAppDevice(t *testing.T, srv *memBlobSyncServer, scope conflictcheckpoint.Scope, id string, now time.Time, seed bool) *appDevice {
	t.Helper()
	d := &appDevice{local: newSQLiteLocalAdapter(t), state: newMemStateStore(), hasData: seed}
	if seed {
		seedHousehold(t, d.local.db)
	}
	engine, err := New(Config{
		Scope:            scope,
		DeviceID:         id,
		Now:              func() time.Time { return now },
		HasLocalDataset:  func() bool { return d.hasData },
		PreserveConflict: func(context.Context, StoredConflict, []byte) error { d.preserved++; return nil },
	}, srv, &fakeCipher{}, d.local, d.state)
	if err != nil {
		t.Fatal(err)
	}
	d.engine = engine
	return d
}

func (d *appDevice) sync(t *testing.T, label string) {
	t.Helper()
	if err := d.engine.SyncOnce(context.Background()); err != nil {
		t.Fatalf("%s: %v", label, err)
	}
	d.hasData = true
	if phase := d.engine.Status().Phase; phase != syncstate.PhaseSynced {
		t.Fatalf("%s: phase = %q (%s), want synced", label, phase, d.engine.Status().Message)
	}
}

func (d *appDevice) addTransaction(t *testing.T, changeID, txID, payee string, now time.Time) {
	t.Helper()
	changes := captureDelta(t, d.local.db, func() {
		if err := d.local.db.PutTransaction(domain.Transaction{
			ID: txID, AccountID: "acc-1", CategoryID: "cat-1",
			Date: now, Amount: money.New(-1000, "USD"), Payee: payee, Desc: payee,
		}); err != nil {
			t.Fatal(err)
		}
	})
	if err := d.engine.EnqueueRecords(changeID, changes); err != nil {
		t.Fatal(err)
	}
}

func (d *appDevice) hasTransaction(t *testing.T, txID string) bool {
	t.Helper()
	_, ok, err := d.local.db.GetTransaction(txID)
	if err != nil {
		t.Fatal(err)
	}
	return ok
}

// TestEstablishedClientsExchangeEditsWithoutConflicts covers a PC and a phone
// that are both signed in: each edit made on one device must reach the other,
// with no conflict checkpoint and no device republishing its stale copy over
// the other's edit.
func TestEstablishedClientsExchangeEditsWithoutConflicts(t *testing.T) {
	srv := newMemBlobSyncServer()
	scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-default"}
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)

	pc := newAppDevice(t, srv, scope, "pc", now, true)
	pc.sync(t, "pc first sync")
	phone := newAppDevice(t, srv, scope, "phone", now, false)
	phone.sync(t, "phone bootstrap")

	pc.addTransaction(t, "pc-1", "tx-pc", "Made on PC", now)
	pc.sync(t, "pc pushes its edit")
	phone.sync(t, "phone pulls the PC edit")
	if !phone.hasTransaction(t, "tx-pc") {
		t.Fatal("phone does not have the PC's edit")
	}

	phone.addTransaction(t, "phone-1", "tx-phone", "Made on phone", now)
	phone.sync(t, "phone pushes its edit")
	pc.sync(t, "pc pulls the phone edit")
	if !pc.hasTransaction(t, "tx-phone") {
		t.Fatal("pc does not have the phone's edit")
	}

	// Both edit different records before either syncs: both edits survive.
	pc.addTransaction(t, "pc-2", "tx-pc-2", "Second PC edit", now)
	phone.addTransaction(t, "phone-2", "tx-phone-2", "Second phone edit", now)
	pc.sync(t, "pc pushes second edit")
	phone.sync(t, "phone merges and pushes second edit")
	pc.sync(t, "pc pulls phone's second edit")

	for name, d := range map[string]*appDevice{"pc": pc, "phone": phone} {
		for _, id := range []string{"tx-1", "tx-pc", "tx-phone", "tx-pc-2", "tx-phone-2"} {
			if !d.hasTransaction(t, id) {
				t.Errorf("%s is missing %s", name, id)
			}
		}
		if d.preserved != 0 {
			t.Errorf("%s preserved %d conflict copies, want 0", name, d.preserved)
		}
		if conflict, _ := d.state.LoadConflict(scope); conflict != nil {
			t.Errorf("%s has an open conflict", name)
		}
	}
}

// A same-record collision pauses both publication and replacement until review.
func TestEstablishedClientsReviewSameRecordEdits(t *testing.T) {
	srv := newMemBlobSyncServer()
	scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-default"}
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)

	pc := newAppDevice(t, srv, scope, "pc", now, true)
	pc.sync(t, "pc first sync")
	phone := newAppDevice(t, srv, scope, "phone", now, false)
	phone.sync(t, "phone bootstrap")

	pc.addTransaction(t, "pc-edit", "tx-1", "PC version", now)
	phone.addTransaction(t, "phone-edit", "tx-1", "Phone version", now)
	pc.sync(t, "pc pushes its version")
	headBefore := srv.head[scope.WorkspaceID]
	for i := 0; i < 3; i++ {
		if err := phone.engine.SyncOnce(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	conflict, _ := phone.state.LoadConflict(scope)
	if conflict == nil || !conflict.RequiresReview || len(conflict.CollidingKeys) != 1 || phone.preserved != 1 || srv.head[scope.WorkspaceID] != headBefore {
		t.Fatal("collision must preserve both copies once and pause")
	}
	if err := phone.engine.ResolveKeepLocal(context.Background()); err != nil {
		t.Fatal(err)
	}
	if phone.preserved == 0 {
		t.Fatal("phone published its copy without preserving the PC's")
	}
	pc.sync(t, "pc takes the settled copy")
	head := srv.head[scope.WorkspaceID]
	for i := 0; i < 3; i++ {
		pc.sync(t, "pc idle")
		phone.sync(t, "phone idle")
	}
	if after := srv.head[scope.WorkspaceID]; after != head {
		t.Fatalf("devices kept republishing: head %d -> %d", head, after)
	}
	for name, d := range map[string]*appDevice{"pc": pc, "phone": phone} {
		row, _, err := d.local.db.GetTransaction("tx-1")
		if err != nil {
			t.Fatal(err)
		}
		if row.Payee != "Phone version" {
			t.Errorf("%s has %q, want the settled phone version", name, row.Payee)
		}
	}
}

func TestUnqueuedLocalEditSurvivesIndependentRemoteEdit(t *testing.T) {
	srv := newMemBlobSyncServer()
	scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-default"}
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)

	pc := newAppDevice(t, srv, scope, "pc", now, true)
	pc.sync(t, "pc first sync")
	phone := newAppDevice(t, srv, scope, "phone", now, false)
	phone.sync(t, "phone bootstrap")

	if err := phone.local.db.PutTransaction(domain.Transaction{
		ID: "tx-unqueued", AccountID: "acc-1", CategoryID: "cat-1",
		Date: now, Amount: money.New(-700, "USD"), Payee: "Not queued", Desc: "Not queued",
	}); err != nil {
		t.Fatal(err)
	}
	pc.addTransaction(t, "pc-1", "tx-pc", "Made on PC", now)
	pc.sync(t, "pc pushes its edit")
	phone.sync(t, "reconcile with an unqueued edit")
	pc.sync(t, "pull previously unqueued edit")
	if !pc.hasTransaction(t, "tx-unqueued") || !phone.hasTransaction(t, "tx-pc") {
		t.Fatal("independent edits did not converge")
	}
	if !phone.hasTransaction(t, "tx-unqueued") {
		t.Fatal("phone lost its unqueued local change")
	}
}

type beforeAppend struct {
	Transport
	once func()
}

func (b *beforeAppend) AppendChanges(ctx context.Context, req backendrpc.AppendChangesRequest) (backendrpc.AppendChangesResponse, error) {
	if f := b.once; f != nil {
		b.once = nil
		f()
	}
	return b.Transport.AppendChanges(ctx, req)
}

func TestSyncInterleavedAppendNeverSkipsOtherDevice(t *testing.T) {
	srv := newMemBlobSyncServer()
	scope := conflictcheckpoint.Scope{ServerID: "s", AccountID: "a", WorkspaceID: "w"}
	now := time.Now().UTC()
	a, b := newAppDevice(t, srv, scope, "a", now, true), newAppDevice(t, srv, scope, "b", now, false)
	a.sync(t, "seed")
	b.sync(t, "join")
	a.addTransaction(t, "a-id", "a-tx", "Groceries", now)
	b.addTransaction(t, "b-id", "b-tx", "Fuel", now)
	a.engine.transport = &beforeAppend{Transport: srv, once: func() { b.sync(t, "concurrent writer") }}
	a.sync(t, "must pull and reconcile before retry")
	b.sync(t, "converge")
	for _, d := range []*appDevice{a, b} {
		if !d.hasTransaction(t, "a-tx") || !d.hasTransaction(t, "b-tx") || d.engine.Status().AppliedSeq != 3 {
			t.Fatal("missing edit or duplicate publish")
		}
	}
	c := WorkspaceCursor{AppliedSeq: 100}
	c.RecordAck("our-write", 102)
	if c.AppliedSeq != 100 || c.ChangesSinceSnapshot != 0 {
		t.Fatal("receipt skipped sequence 101")
	}
}

func TestDeviceFirstDeleteEditAndNoResurrection(t *testing.T) {
	for _, edit := range []bool{false, true} {
		srv := newMemBlobSyncServer()
		scope := conflictcheckpoint.Scope{ServerID: "s", AccountID: "a", WorkspaceID: "w"}
		now := time.Now().UTC()
		a, b := newAppDevice(t, srv, scope, "a", now, true), newAppDevice(t, srv, scope, "b", now, false)
		a.sync(t, "seed")
		b.sync(t, "join")
		if _, err := a.local.db.DeleteTransaction("tx-1"); err != nil {
			t.Fatal(err)
		}
		a.sync(t, "delete")
		if edit {
			b.addTransaction(t, "replace", "tx-1", "New value", now)
		} else {
			b.addTransaction(t, "new", "tx-2", "Other", now)
		}
		if err := b.engine.SyncOnce(context.Background()); err != nil {
			t.Fatal(err)
		}
		if edit {
			if b.engine.Status().Phase != syncstate.PhaseConflict || !b.hasTransaction(t, "tx-1") {
				t.Fatal("deletion overwrote concurrent edit")
			}
		} else {
			a.sync(t, "observe disjoint change")
			if b.hasTransaction(t, "tx-1") || a.hasTransaction(t, "tx-1") || !a.hasTransaction(t, "tx-2") {
				t.Fatal("merged copy resurrected the deletion")
			}
		}
	}
}

func TestDeviceFirstCanonicalHash(t *testing.T) {
	a := newSQLiteLocalAdapter(t)
	seedHousehold(t, a.db)
	raw, err := a.ExportRedactedJSON()
	if err != nil {
		t.Fatal(err)
	}
	rows, err := sharedRows(raw)
	if err != nil {
		t.Fatal(err)
	}
	sorted, err := encodeSharedRows(rows)
	if err != nil {
		t.Fatal(err)
	}
	if !sameDataset(raw, sorted) {
		t.Fatal("JSON formatting changed dataset identity")
	}
}

func TestLargeDeviceDeletionNeedsReviewEvenWithoutARemoteEdit(t *testing.T) {
	srv := newMemBlobSyncServer()
	scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-default"}
	now := time.Now().UTC()
	d := newAppDevice(t, srv, scope, "pc", now, true)
	for i := 0; i < 40; i++ {
		id := "tx-" + strconv.Itoa(i)
		d.addTransaction(t, "add-"+id, id, "Test", now)
	}
	d.sync(t, "seed")
	for i := 0; i < 30; i++ {
		if ok, err := d.local.db.DeleteTransaction("tx-" + strconv.Itoa(i)); err != nil || !ok {
			t.Fatalf("delete: %v %v", ok, err)
		}
	}
	ctx := context.Background()
	if err := d.engine.SyncOnce(ctx); err != nil || d.preserved != 1 || d.engine.Status().Phase != syncstate.PhaseConflict {
		t.Fatalf("missing review: %v %+v", err, d.engine.Status())
	}
	other := newAppDevice(t, srv, scope, "phone", now, false)
	other.sync(t, "read before confirmation")
	if !other.hasTransaction(t, "tx-0") {
		t.Fatal("deletion leaked before confirmation")
	}
	if err := d.engine.ResolveKeepLocal(ctx); err != nil || d.engine.Status().Phase != syncstate.PhaseSynced {
		t.Fatalf("confirm deletion: %v %+v", err, d.engine.Status())
	}
}

func TestLocalEditDuringInitialUploadRetriesWithoutConflict(t *testing.T) {
	srv := newMemBlobSyncServer()
	scope := conflictcheckpoint.Scope{ServerID: "s", AccountID: "a", WorkspaceID: "w"}
	now := time.Now().UTC()
	a := newAppDevice(t, srv, scope, "pc", now, true)
	a.engine.cfg.LocalRevision = a.local.db.Rev
	a.engine.cfg.OnStatus = func(s StatusSnapshot) {
		if s.Phase == syncstate.PhaseError || s.Phase == syncstate.PhaseConflict {
			t.Fatalf("ordinary concurrent edit surfaced as %s: %s", s.Phase, s.Message)
		}
	}
	a.engine.transport = &beforeAppend{Transport: srv, once: func() {
		if err := a.local.db.PutTransaction(domain.Transaction{
			ID: "during-upload", AccountID: "acc-1", CategoryID: "cat-1",
			Date: now, Amount: money.New(-700, "USD"), Payee: "Late change",
		}); err != nil {
			t.Fatal(err)
		}
	}}
	a.sync(t, "first sync while editing")
	b := newAppDevice(t, srv, scope, "phone", now, false)
	b.sync(t, "read the committed edit")
	if !b.hasTransaction(t, "during-upload") || b.engine.Status().AppliedSeq != 2 {
		t.Fatal("concurrent edit was lost or published twice")
	}
}
