// SPDX-License-Identifier: MIT

package syncengine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

var (
	errClosed = errors.New("the app was closed")
	errLost   = errors.New("the answer was lost")
)

// party is some devices and one server. Whenever a device talks to the server or writes something
// down, the others may do something first, the answer may get lost, or the app may be closed.
type party struct {
	t       *testing.T
	rnd     *rand.Rand
	server  *memBlobSyncServer
	devices []*device
	calm    bool // nothing goes wrong any more
	depth   int
	ids     int
	decided bool // a person or a rule had to choose between two copies
	added   map[string]bool
	trace   []string
}

// device keeps its data and its place in the log when the app is closed. It is the transport, the
// state and the data of its engine.
type device struct {
	*memStateStore
	h      *party
	name   string
	local  *sqliteLocalAdapter
	engine *Engine
	busy   bool
	closed bool
}

var devicesScope = conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-1"}

func newDevices(t *testing.T, seed uint64, count int) *party {
	h := &party{t: t, rnd: rand.New(rand.NewPCG(seed, 1)), server: newMemBlobSyncServer(), added: map[string]bool{}, calm: true}
	for n := range count {
		d := &device{memStateStore: newMemStateStore(), h: h, name: string(rune('A' + n)), local: newSQLiteLocalAdapter(t)}
		if n == 0 {
			seedHousehold(t, d.local.db)
		}
		h.devices = append(h.devices, d)
		d.open()
		if err := d.engine.SyncOnce(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	h.calm = false
	return h
}

func (h *party) note(format string, a ...any) {
	h.trace = append(h.trace, fmt.Sprintf(format, a...))
}

func (h *party) chance(percent int) bool { return !h.calm && h.rnd.IntN(100) < percent }

// open starts the app of a device from what it wrote down.
func (d *device) open() {
	engine, err := New(Config{Scope: devicesScope, DeviceID: d.name, PageLimit: 2, SnapshotInterval: 3,
		Now: func() time.Time { return time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC) },
		NewID: func() string {
			d.h.ids++
			return fmt.Sprintf("%s-%d", d.name, d.h.ids)
		},
	}, d, &fakeCipher{}, d, d)
	if err != nil {
		d.h.t.Fatal(err)
	}
	d.engine, d.closed = engine, false
}

// meanwhile lets the others do something, and may close the app of d.
func (d *device) meanwhile(what string) error {
	if d.closed {
		return errClosed
	}
	if d.h.depth < 2 && d.h.chance(25) {
		d.h.depth++
		d.h.act()
		d.h.depth--
	}
	if d.h.chance(4) {
		d.h.note("%s is closed at %s", d.name, what)
		d.closed = true
		return errClosed
	}
	return nil
}

func (d *device) AppendChanges(ctx context.Context, req backendrpc.AppendChangesRequest) (backendrpc.AppendChangesResponse, error) {
	if err := d.meanwhile("sending"); err != nil {
		return backendrpc.AppendChangesResponse{}, err
	}
	out, err := d.h.server.AppendChanges(ctx, req)
	d.h.note("%s sends %d as %v", d.name, len(req.Changes), out.Seqs)
	if err == nil && d.h.chance(10) {
		d.h.note("and does not hear of it")
		return backendrpc.AppendChangesResponse{}, errLost
	}
	return out, errors.Join(err, d.meanwhile("having sent"))
}

func (d *device) ListChanges(ctx context.Context, req backendrpc.ListChangesRequest) (backendrpc.ListChangesResponse, error) {
	if err := d.meanwhile("asking"); err != nil {
		return backendrpc.ListChangesResponse{}, err
	}
	return d.h.server.ListChanges(ctx, req)
}

func (d *device) PutSnapshot(ctx context.Context, req backendrpc.PutSnapshotRequest) (backendrpc.PutSnapshotResponse, error) {
	if err := d.meanwhile("sending a snapshot"); err != nil {
		return backendrpc.PutSnapshotResponse{}, err
	}
	out, err := d.h.server.PutSnapshot(ctx, req)
	if out.Accepted {
		d.h.note("%s sends a snapshot up to %d", d.name, req.CoversSeq)
		if d.h.chance(50) {
			d.h.server.pruneBefore(req.Workspace, req.CoversSeq)
			d.h.note("the server tidies up to %d", req.CoversSeq)
		}
	}
	return out, err
}

func (d *device) GetSnapshot(ctx context.Context, req backendrpc.GetSnapshotRequest) (backendrpc.GetSnapshotResponse, error) {
	if err := d.meanwhile("asking for the snapshot"); err != nil {
		return backendrpc.GetSnapshotResponse{}, err
	}
	return d.h.server.GetSnapshot(ctx, req)
}

func (d *device) SaveCursor(c WorkspaceCursor) error {
	if err := d.meanwhile("saving its place"); err != nil {
		return err
	}
	return d.memStateStore.SaveCursor(c)
}

func (d *device) SaveOutbox(entries []OutboxEntry) error {
	if err := d.meanwhile("saving its outbox"); err != nil {
		return err
	}
	return d.memStateStore.SaveOutbox(entries)
}

func (d *device) SaveConflict(c StoredConflict) error {
	if err := d.meanwhile("saving a conflict"); err != nil {
		return err
	}
	d.h.decided = true
	d.h.note("%s has a conflict at %d", d.name, c.ServerHeadSeq)
	return d.memStateStore.SaveConflict(c)
}

func (d *device) ExportRedactedJSON() ([]byte, error) { return d.local.ExportRedactedJSON() }

func (d *device) Units() (currency.Units, error) { return d.local.Units() }

func (d *device) ApplyRemoteChanges(changes []store.RecordChange, units currency.Units) error {
	if err := d.meanwhile("applying"); err != nil {
		return err
	}
	return d.local.ApplyRemoteChanges(changes, units)
}

func (d *device) ApplyRemoteSnapshot(raw []byte) error {
	if err := d.meanwhile("applying a snapshot"); err != nil {
		return err
	}
	return d.local.ApplyRemoteSnapshot(raw)
}

// change writes something down in the app of d, in the same step as its place in the outbox.
func (d *device) change() {
	t, h := d.h.t, d.h
	if d.closed {
		d.open()
	}
	all, err := d.local.db.ListTransactions()
	if err != nil {
		t.Fatal(err)
	}
	h.ids++
	txn := domain.Transaction{ID: fmt.Sprintf("tx-%s-%d", d.name, h.ids), AccountID: "acc-1", CategoryID: "cat-1", Date: time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)}
	kind := h.rnd.IntN(10)
	txn.Payee, txn.Desc, txn.Amount = "Shop", fmt.Sprintf("by %s, %d", d.name, h.ids), money.New(int64(-h.ids), "USD")
	if len(all) > 0 && kind < 4 {
		txn = all[h.rnd.IntN(len(all))]
		txn.Amount = money.New(int64(-1-h.rnd.IntN(3)), "USD") // may well become what it was before
	}
	delta := captureDelta(t, d.local.db, func() {
		if kind == 0 && len(all) > 0 {
			_, err = d.local.db.DeleteTransaction(txn.ID)
		} else {
			err = d.local.db.PutTransaction(txn)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(delta) == 0 {
		h.note("%s sets %s to what it was", d.name, txn.ID) // nothing to send, and no say in what stays
		return
	}
	if delta[0].After == nil {
		delete(h.added, txn.ID)
	} else {
		h.added[txn.ID] = true
	}
	outbox, _ := d.LoadOutbox()
	cursor, _ := d.LoadCursor(devicesScope)
	id := fmt.Sprintf("change-%d", h.ids)
	h.note("%s: %s changes %s (%d)", id, d.name, txn.ID, kind)
	if err := d.memStateStore.SaveOutbox(EnqueueOutbox(outbox, OutboxEntry{
		ChangeID: id, ServerID: devicesScope.ServerID, AccountID: devicesScope.AccountID, WorkspaceID: devicesScope.WorkspaceID,
		DeviceID: d.name, BaseSeq: cursor.AppliedSeq, Kind: BatchKindRecords, Changes: delta,
	})); err != nil {
		t.Fatal(err)
	}
}

func (d *device) sync() {
	d.busy = true
	defer func() { d.busy = false }()
	if d.closed {
		d.open()
	}
	ctx := d.h.t.Context()
	var err error
	if conflict, _ := d.LoadConflict(devicesScope); conflict != nil && (d.h.calm || d.h.rnd.IntN(2) == 0) {
		choice := d.h.rnd.IntN(4)
		d.h.note("%s decides: %d", d.name, choice)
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
	if err != nil && (d.h.calm || !errors.Is(err, errClosed) && !errors.Is(err, errLost)) {
		d.h.fail("%s cannot sync: %v", d.name, err)
	}
	d.h.note("%s is at %d", d.name, d.cursors[devicesScope].AppliedSeq)
	d.check()
}

// check looks that a device that has no conflict and nothing to send has everything up to its place.
func (d *device) check() {
	cursor := d.cursors[devicesScope]
	if d.closed || len(d.outbox) > 0 || len(cursor.Ahead) > 0 || d.conflicts[devicesScope] != nil {
		return
	}
	raw, err := d.local.ExportRedactedJSON()
	if err != nil {
		d.h.t.Fatal(err)
	}
	if want := d.h.upTo(cursor.AppliedSeq); want != nil && !bytes.Equal(raw, want) {
		d.h.fail("%s says it has everything up to %d, and has\n%s\nwant\n%s", d.name, cursor.AppliedSeq, raw, want)
	}
}

// upTo is the household with the changes of the log up to seq, or nil when the server cannot say.
func (h *party) upTo(seq int64) []byte {
	snap := h.server.snapshots[devicesScope.WorkspaceID]
	if !snap.Found || snap.CoversSeq > seq {
		return nil
	}
	plain, _ := (&fakeCipher{}).Decrypt(context.Background(), snap.Blob)
	var log []ChangeBatch
	for _, ch := range h.server.changes[devicesScope.WorkspaceID] {
		if ch.Seq > snap.CoversSeq && ch.Seq <= seq {
			raw, _ := (&fakeCipher{}).Decrypt(context.Background(), ch.Blob)
			batch, err := DecodeChangeBatch(raw)
			if err != nil {
				h.t.Fatal(err)
			}
			log = append(log, batch)
		}
	}
	out, err := materializeSnapshotWithBatches(plain, log)
	if err != nil {
		h.t.Fatal(err)
	}
	return out
}

func (h *party) fail(format string, a ...any) {
	h.t.Helper()
	for _, line := range h.trace {
		h.t.Log(line)
	}
	h.t.Fatalf(format, a...)
}

func (h *party) act() {
	d := h.devices[h.rnd.IntN(len(h.devices))]
	if d.busy {
		return // one thing at a time on one device
	}
	if h.rnd.IntN(3) == 0 {
		d.sync()
	} else {
		d.change()
	}
}

// Two or three devices are used at the same time, answers get lost and the app is closed at any
// moment. A device that says it is up to date has every change the server took, and in the end all
// have the same, byte for byte. SYNC_RUNS sets how many households are tried.
func TestDevicesEndTheSame(t *testing.T) {
	runs := 150
	if n, err := strconv.Atoi(os.Getenv("SYNC_RUNS")); err == nil {
		runs = n
	}
	alone := 0
	for seed := range runs {
		t.Run(strconv.Itoa(seed), func(t *testing.T) {
			h := newDevices(t, uint64(seed), 2+seed%2)
			for range 12 {
				h.act()
			}
			h.calm = true
			for round := 0; ; round++ {
				at := map[int64]bool{}
				rest := 0
				for _, d := range h.devices {
					d.sync()
					cursor := d.cursors[devicesScope]
					at[cursor.AppliedSeq] = true
					rest += len(d.outbox)
					if d.conflicts[devicesScope] != nil {
						rest++
					}
				}
				if rest == 0 && len(at) == 1 {
					break
				}
				if round == 40 {
					h.fail("the devices do not come to an end")
				}
			}
			first, err := h.devices[0].local.ExportRedactedJSON()
			if err != nil {
				t.Fatal(err)
			}
			fresh := &device{memStateStore: newMemStateStore(), h: h, name: "new", local: newSQLiteLocalAdapter(t)}
			fresh.open()
			if err := fresh.engine.SyncOnce(t.Context()); err != nil {
				t.Fatal(err)
			}
			for _, d := range append(h.devices[1:], fresh) {
				if other, err := d.local.ExportRedactedJSON(); err != nil || !bytes.Equal(first, other) {
					h.fail("%s differs from A (%v):\n%s\nand\n%s", d.name, err, other, first)
				}
			}
			if h.decided {
				return // somebody chose what stays
			}
			alone++
			for id := range h.added {
				if _, ok, _ := h.devices[0].local.db.GetTransaction(id); !ok {
					h.fail("%s is gone, and nobody was asked", id)
				}
			}
		})
	}
	t.Logf("%d of %d households needed no decision", alone, runs)
}
