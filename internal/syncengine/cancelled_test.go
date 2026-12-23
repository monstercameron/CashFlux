// SPDX-License-Identifier: MIT

package syncengine

import (
	"context"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// two are two devices that have the same household and one server.
func two(t *testing.T) (server *memBlobSyncServer, a, b *device) {
	t.Helper()
	h := newDevices(t, 0, 2)
	h.calm = true
	return h.server, h.devices[0], h.devices[1]
}

// write lets d do something and puts it into its outbox under id.
func (d *device) write(id string, do func() error) {
	t := d.h.t
	t.Helper()
	var err error
	delta := captureDelta(t, d.local.db, func() { err = do() })
	if err != nil {
		t.Fatal(err)
	}
	if err := d.engine.EnqueueRecords(id, delta); err != nil {
		t.Fatal(err)
	}
}

func (d *device) put(t *testing.T, id string, cents int64) func() error {
	t.Helper()
	txn, found, err := d.local.db.GetTransaction(id)
	if err != nil {
		t.Fatal(err)
	}
	if !found {
		txn = domain.Transaction{ID: id, AccountID: "acc-1", CategoryID: "cat-1", Payee: "Shop", Date: time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)}
	}
	txn.Amount = money.New(cents, "USD")
	return func() error { return d.local.db.PutTransaction(txn) }
}

func syncAll(t *testing.T, devices ...*device) {
	t.Helper()
	for _, d := range devices {
		if err := d.engine.SyncOnce(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
}

// The server took a new entry, and the app was closed before it wrote that down. Then the entry was
// deleted. What waits comes to nothing, and still the other device's snapshot has the entry in it.
func TestAnEntryDeletedBeforeItsAnswerCameDoesNotComeBack(t *testing.T) {
	server, a, b := two(t)
	outbox, _ := b.LoadOutbox()
	b.write("add", b.put(t, "tx-new", -100))
	waiting, _ := b.LoadOutbox()
	place, _ := b.LoadCursor(devicesScope)
	syncAll(t, b)
	if err := b.memStateStore.SaveOutbox(append(outbox, waiting...)); err != nil { // as if closed before the answer
		t.Fatal(err)
	}
	if err := b.memStateStore.SaveCursor(place); err != nil {
		t.Fatal(err)
	}
	b.write("delete", func() error { _, err := b.local.db.DeleteTransaction("tx-new"); return err })

	syncAll(t, a)
	raw, err := a.ExportRedactedJSON()
	if err != nil {
		t.Fatal(err)
	}
	head := server.head["ws-1"]
	if out, err := server.PutSnapshot(t.Context(), backendrpc.PutSnapshotRequest{Workspace: "ws-1", CoversSeq: head, Blob: sealed(t, raw)}); err != nil || !out.Accepted {
		t.Fatalf("snapshot up to %d: %+v, %v", head, out, err)
	}
	server.pruneBefore("ws-1", head)

	syncAll(t, b)
	if _, back, _ := b.local.db.GetTransaction("tx-new"); back {
		t.Error("the deleted entry came back")
	}
	conflict, _ := b.LoadConflict(devicesScope)
	if conflict == nil {
		t.Fatal("the device took the snapshot for all there is, with changes still waiting")
	}
	if _, err := b.engine.ResolveMerge(t.Context(), PreferLocal); err != nil {
		t.Fatal(err)
	}
	syncAll(t, a)
	for _, d := range []*device{a, b} {
		if _, back, _ := d.local.db.GetTransaction("tx-new"); back {
			t.Errorf("%s has the deleted entry after the merge", d.name)
		}
	}
}

// Somebody changes an entry and changes it back, while another device changes it as well. Both steps
// are sent, so the entry ends as it was for all the others.
func TestAChangeThatWasTakenBackStillMeetsTheOther(t *testing.T) {
	_, a, b := two(t)
	a.write("new", a.put(t, "tx-both", -100))
	syncAll(t, a, b)
	b.write("there", b.put(t, "tx-both", -200))
	b.write("and-back", b.put(t, "tx-both", -100))
	a.write("other", a.put(t, "tx-both", -300))
	syncAll(t, a, b)
	if conflict, _ := b.LoadConflict(devicesScope); conflict == nil {
		t.Error("nobody was asked")
	}
}

// tidied lets something happen just before the second page is read.
type tidied struct {
	*device
	asked  int
	before func()
}

func (s *tidied) ListChanges(ctx context.Context, req backendrpc.ListChangesRequest) (backendrpc.ListChangesResponse, error) {
	if s.asked++; s.asked == 2 {
		s.before()
	}
	return s.device.ListChanges(ctx, req)
}

// Another device sends a snapshot and the server tidies its log up to it, while this one is between
// two pages. The rest is in the snapshot, and it does not wait for a later try.
func TestTheLogIsTidiedWhileItIsRead(t *testing.T) {
	server, a, b := two(t)
	ids := []string{"tx-1a", "tx-2a", "tx-3a", "tx-4a", "tx-5a"}
	for _, id := range ids {
		a.write("add-"+id, a.put(t, id, -100))
	}
	a.engine.cfg.SnapshotInterval = 1000
	syncAll(t, a)
	raw, err := a.ExportRedactedJSON()
	if err != nil {
		t.Fatal(err)
	}
	b.engine.transport = &tidied{device: b, before: func() {
		head := server.head["ws-1"]
		if out, err := server.PutSnapshot(t.Context(), backendrpc.PutSnapshotRequest{Workspace: "ws-1", CoversSeq: head, Blob: sealed(t, raw)}); err != nil || !out.Accepted {
			t.Fatalf("snapshot up to %d: %+v, %v", head, out, err)
		}
		server.pruneBefore("ws-1", head)
	}}
	syncAll(t, b)
	checkBought(t, b.local, ids...)
	if cursor, _ := b.LoadCursor(devicesScope); cursor.AppliedSeq != server.head["ws-1"] {
		t.Errorf("up to %d of %d", cursor.AppliedSeq, server.head["ws-1"])
	}
}

func sealed(t *testing.T, raw []byte) []byte {
	t.Helper()
	out, err := (&fakeCipher{}).Encrypt(t.Context(), raw)
	if err != nil {
		t.Fatal(err)
	}
	return out
}
