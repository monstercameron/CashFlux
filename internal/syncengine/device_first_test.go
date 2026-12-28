// SPDX-License-Identifier: MIT

// The two-device cases of #288, adapted from emachado9202/CashFlux@c8666dbd (issue #283).
package syncengine

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/syncstate"
)

// appDevice builds an engine configured the way internal/websync configures it: without
// PreserveConflict, so both sides are combined and a collision waits for the person.
type appDevice struct {
	engine *Engine
	local  *sqliteLocalAdapter
	state  *memStateStore
}

func newAppDevice(t *testing.T, srv *memBlobSyncServer, scope conflictcheckpoint.Scope, id string, now time.Time, seed bool) *appDevice {
	t.Helper()
	d := &appDevice{local: newSQLiteLocalAdapter(t), state: newMemStateStore()}
	if seed {
		seedHousehold(t, d.local.db)
	}
	engine, err := New(Config{
		Scope:    scope,
		DeviceID: id,
		Now:      func() time.Time { return now },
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
	if conflict == nil || len(conflict.CollidingKeys) != 1 || srv.head[scope.WorkspaceID] != headBefore {
		t.Fatal("a collision must keep both copies and pause")
	}
	if err := phone.engine.ResolveKeepLocal(context.Background()); err != nil {
		t.Fatal(err)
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
	now := time.Date(2026, 5, 14, 10, 0, 0, 0, time.UTC)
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

// The changes that wait on a device belong to the question about them until it is answered, whatever
// the server does meanwhile. Combine both could otherwise not tell what is new here and what is gone.
func TestTheQuestionKeepsWhatWaits(t *testing.T) {
	scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-default"}
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	for name, meanwhile := range map[string]func(t *testing.T, srv *memBlobSyncServer, common int64, pc, phone *appDevice){
		"the server went back to what both had": func(_ *testing.T, srv *memBlobSyncServer, common int64, _, _ *appDevice) {
			changes := srv.changes[scope.WorkspaceID]
			srv.changes[scope.WorkspaceID] = slices.DeleteFunc(changes, func(c backendrpc.BlobChange) bool { return c.Seq > common })
			srv.head[scope.WorkspaceID] = common
		},
		"the server cleared its log": func(t *testing.T, srv *memBlobSyncServer, _ int64, pc, _ *appDevice) {
			raw, err := pc.local.ExportRedactedJSON()
			if err != nil {
				t.Fatal(err)
			}
			blob, err := (&fakeCipher{}).Encrypt(t.Context(), raw)
			if err != nil {
				t.Fatal(err)
			}
			head := srv.head[scope.WorkspaceID]
			srv.snapshots[scope.WorkspaceID] = backendrpc.GetSnapshotResponse{Found: true, CoversSeq: head, Blob: blob}
			srv.pruneBefore(scope.WorkspaceID, head)
		},
		"keeping this device's came too late": func(t *testing.T, _ *memBlobSyncServer, _ int64, pc, phone *appDevice) {
			pc.addTransaction(t, "pc-goes-on", "tx-pc", "PC goes on", now)
			pc.sync(t, "pc goes on")
			if err := phone.engine.ResolveKeepLocal(t.Context()); err != nil {
				t.Logf("keeping the phone's: %v", err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			srv := newMemBlobSyncServer()
			pc := newAppDevice(t, srv, scope, "pc", now, true)
			pc.sync(t, "pc first sync")
			phone := newAppDevice(t, srv, scope, "phone", now, false)
			phone.sync(t, "phone bootstrap")
			common := srv.head[scope.WorkspaceID]

			pc.addTransaction(t, "pc-edit", "tx-1", "PC version", now)
			phone.addTransaction(t, "phone-edit", "tx-1", "Phone version", now)
			phone.addTransaction(t, "phone-new", "tx-phone", "New on the phone", now)
			pc.sync(t, "pc pushes its version")
			ask := func() *StoredConflict {
				t.Helper()
				if err := phone.engine.SyncOnce(t.Context()); err != nil {
					t.Fatal(err)
				}
				conflict, err := phone.state.LoadConflict(scope)
				if err != nil || conflict == nil {
					t.Fatalf("no question: %v", err)
				}
				return conflict
			}
			ask()
			meanwhile(t, srv, common, pc, phone)
			var waiting []string
			for _, c := range ask().PendingChanges {
				waiting = append(waiting, c.ID)
			}
			if !slices.Contains(waiting, "tx-1") || !slices.Contains(waiting, "tx-phone") {
				t.Errorf("only these still wait: %v", waiting)
			}
		})
	}
}
