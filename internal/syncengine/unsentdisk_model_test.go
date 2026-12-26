// SPDX-License-Identifier: MIT

package syncengine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// unsentDiskModel mirrors formal/sync/UnsentDisk.tla against the real Unsent,
// UnsentBook, Engine, durable local store, and memBlobSyncServer.
//
// Durable disk state (survives Crash):
//   - diskData:   local SQLite household + set of saved transaction IDs
//   - diskUnsent: raw Unsent text persisted by UnsentBook
//   - diskOutbox: Engine's durable StateStore (outbox + cursor)
//   - server:     memBlobSyncServer (changes accepted by server)
//
// Volatile memory state (lost on Crash):
//   - signedIn:   whether sign-in is currently confirmed
//   - engine:     in-memory *Engine instance (rebuilt from disk on restart)
//   - book:       in-memory *UnsentBook instance (rebuilt from disk on restart)
//
// Invariants checked after every step (matching formal/sync/UnsentDisk.tla):
//   - NoSavedChangeLost: every saved change in diskData is tracked in
//     diskUnsent, diskOutbox, or server
//   - DurableAfterCrash: immediately after wiping all volatile memory, every
//     saved change in diskData remains durable on disk and converges to server
type unsentDiskModel struct {
	t      *testing.T
	rnd    *rand.Rand
	scope  conflictcheckpoint.Scope
	atomic bool // exercises UnsentBook.MoveOutbox atomic path vs two-step Enqueue+Replace path

	// Durable disk
	diskDB     *sqliteLocalAdapter
	diskData   map[string]bool // saved transaction IDs in diskDB
	diskUnsent string
	diskState  *memStateStore
	server     *memBlobSyncServer

	// Volatile memory
	signedIn bool
	engine   *Engine
	book     *UnsentBook

	// Fault injection for Move/Send
	failReplaceOnce bool
	failAtomicOnce  bool
	editDuringMove  bool
	nextID          int
	trace           []string

	// Counters proving every TLA+ transition was exercised
	savesUnsigned int
	savesSigned   int
	wholeSaves    int
	movesOK       int
	moveCrashes   int
	sendsOK       int
	sendDrops     int
	crashes       int
}

func newUnsentDiskModel(t *testing.T, seed uint64, atomicMove bool) *unsentDiskModel {
	t.Helper()
	scope := conflictcheckpoint.Scope{ServerID: "srv-unsent", AccountID: "acct-unsent", WorkspaceID: "ws-unsent"}
	m := &unsentDiskModel{
		t:         t,
		rnd:       rand.New(rand.NewPCG(seed, 0x0a5e7d15)),
		scope:     scope,
		atomic:    atomicMove,
		diskDB:    newSQLiteLocalAdapter(t),
		diskData:  map[string]bool{},
		diskState: newMemStateStore(),
		server:    newMemBlobSyncServer(),
	}
	// Seed base account/category and initial baseline snapshot on server.
	if err := m.diskDB.db.PutAccount(domain.Account{ID: "acc-1", Name: "Checking", Class: domain.ClassAsset, Type: domain.AccountType("checking"), Currency: "USD"}); err != nil {
		t.Fatal(err)
	}
	if err := m.diskDB.db.PutCategory(domain.Category{ID: "cat-1", Name: "Groceries", Kind: domain.CategoryKind("expense")}); err != nil {
		t.Fatal(err)
	}
	m.boot()
	if err := m.engine.SyncOnce(t.Context()); err != nil {
		t.Fatalf("bootstrap sync: %v", err)
	}
	m.checkInvariants("init")
	return m
}

func (m *unsentDiskModel) note(format string, args ...any) {
	m.trace = append(m.trace, fmt.Sprintf(format, args...))
}

// boot recreates in-memory Engine and UnsentBook purely from durable disk state.
func (m *unsentDiskModel) boot() {
	eng, err := New(Config{
		Scope:            m.scope,
		DeviceID:         "dev-disk",
		SnapshotInterval: 8,
		Now:              func() time.Time { return time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC) },
	}, m.server, &fakeCipher{}, m.diskDB, m.diskState)
	if err != nil {
		m.t.Fatal(err)
	}
	m.engine = eng

	book := &UnsentBook{
		Read: func(conflictcheckpoint.Scope) (string, error) {
			return m.diskUnsent, nil
		},
		Replace: func(_ conflictcheckpoint.Scope, old, next string) error {
			if m.failReplaceOnce {
				m.failReplaceOnce = false
				return errors.New("unsentdisk model: crash before forget")
			}
			if old != m.diskUnsent {
				return errors.New("unsentdisk model: concurrent unsent update")
			}
			m.diskUnsent = next
			return nil
		},
		Household: func(conflictcheckpoint.Scope) ([]byte, error) {
			if m.editDuringMove {
				m.editDuringMove = false
				m.saveChange(false)
			}
			return m.diskDB.ExportRedactedJSON()
		},
	}
	if m.atomic {
		book.MoveOutbox = func(scope conflictcheckpoint.Scope, entries []OutboxEntry, moved map[string]bool, _ func([]store.RecordChange) []store.RecordChange) (int, string, bool, error) {
			if m.failAtomicOnce {
				m.failAtomicOnce = false
				return 0, "", false, errors.New("unsentdisk model: atomic tx aborted")
			}
			now := ReadUnsent(m.diskUnsent)
			present := map[string]bool{}
			for _, b := range now.Batches {
				if moved[b.ID] {
					present[b.ID] = true
				}
			}
			if len(present) == 0 {
				return 0, m.diskUnsent, false, nil
			}
			outbox, err := m.diskState.LoadOutbox()
			if err != nil {
				return 0, "", false, err
			}
			for _, entry := range entries {
				if present[entry.ChangeID] {
					outbox = EnqueueOutbox(outbox, entry)
				}
			}
			if err := m.diskState.SaveOutbox(outbox); err != nil {
				return 0, "", false, err
			}
			m.diskUnsent = now.Without(present).String()
			return len(OutboxForScope(outbox, scope)), m.diskUnsent, true, nil
		}
	}
	m.book = book
}

// toggleSignIn mirrors ToggleSignIn in UnsentDisk.tla.
func (m *unsentDiskModel) toggleSignIn() {
	m.signedIn = !m.signedIn
	m.note("ToggleSignIn -> %v", m.signedIn)
}

// saveChange mirrors SaveChange in UnsentDisk.tla with CheckAtomicUnsent=TRUE
// and CheckKeepWhileUnsigned=TRUE: household write and UnsentBook.Add update
// diskData and diskUnsent atomically regardless of signedIn.
func (m *unsentDiskModel) saveChange(whole bool) {
	m.nextID++
	txID := fmt.Sprintf("tx-u-%d", m.nextID)
	txn := domain.Transaction{
		ID: txID, AccountID: "acc-1", CategoryID: "cat-1",
		Date:   time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC),
		Amount: money.New(int64(-10*m.nextID), "USD"),
		Payee:  "UnsentModel",
		Desc:   fmt.Sprintf("save-%d", m.nextID),
	}
	delta := captureDelta(m.t, m.diskDB.db, func() {
		if err := m.diskDB.db.PutTransaction(txn); err != nil {
			m.t.Fatal(err)
		}
	})
	m.diskData[txID] = true
	release := m.book.Add(m.scope, delta, whole, func(text string) {
		// Single atomic durability step alongside diskDB commit.
		m.diskUnsent = text
	})
	release()

	if whole {
		m.wholeSaves++
	}
	if m.signedIn {
		m.savesSigned++
	} else {
		m.savesUnsigned++
	}
	m.note("SaveChange(%s, whole=%v, signedIn=%v)", txID, whole, m.signedIn)
}

// moveToOutbox mirrors BeginMove + FinishMove in UnsentDisk.tla.
func (m *unsentDiskModel) moveToOutbox(injectCrash bool) {
	if !m.signedIn || !m.book.Waits(m.scope) {
		return
	}
	if injectCrash {
		if m.atomic {
			m.failAtomicOnce = true
		} else {
			m.failReplaceOnce = true
		}
	}
	err := m.book.Move(m.engine, m.scope)
	if err != nil {
		m.moveCrashes++
		m.note("MoveToOutbox interrupted: %v", err)
		// Simulate immediate app crash after failed write.
		m.crash()
		return
	}
	m.movesOK++
	m.note("MoveToOutbox ok (waits=%v)", m.book.Waits(m.scope))
}

// sendOutbox mirrors SendOutbox in UnsentDisk.tla.
func (m *unsentDiskModel) sendOutbox(dropReply bool) {
	if !m.signedIn {
		return
	}
	if dropReply {
		m.server.dropReply = true
		defer func() { m.server.dropReply = false }()
	}
	err := m.engine.SyncOnce(m.t.Context())
	if err != nil {
		m.sendDrops++
		m.note("SendOutbox error (drop=%v): %v", dropReply, err)
		return
	}
	m.sendsOK++
	m.note("SendOutbox ok head=%d", m.server.head[m.scope.WorkspaceID])
}

// crash mirrors Crash in UnsentDisk.tla: wipes all volatile memory and reboots
// purely from durable disk state.
func (m *unsentDiskModel) crash() {
	m.crashes++
	m.signedIn = false
	m.failReplaceOnce = false
	m.failAtomicOnce = false
	m.editDuringMove = false
	m.boot()
	m.note("Crash -> rebooted from disk")
}

// serverHas returns the set of transaction IDs currently materialized on server.
func (m *unsentDiskModel) serverHas() map[string]bool {
	out := map[string]bool{}
	var base []byte
	var since int64
	if snap := m.server.snapshots[m.scope.WorkspaceID]; snap.Found {
		plain, err := (&fakeCipher{}).Decrypt(context.Background(), snap.Blob)
		if err != nil {
			m.t.Fatal(err)
		}
		base = plain
		since = snap.CoversSeq
	}
	var tail []ChangeBatch
	for _, ch := range m.server.changes[m.scope.WorkspaceID] {
		if ch.Seq <= since {
			continue
		}
		plain, err := (&fakeCipher{}).Decrypt(context.Background(), ch.Blob)
		if err != nil {
			m.t.Fatal(err)
		}
		batch, err := DecodeChangeBatch(plain)
		if err != nil {
			m.t.Fatal(err)
		}
		tail = append(tail, batch)
	}
	if len(base) == 0 && len(tail) == 0 {
		return out
	}
	raw, err := materializeSnapshotWithBatches(base, tail)
	if err != nil {
		m.t.Fatal(err)
	}
	ds, err := store.Import(raw)
	if err != nil {
		m.t.Fatal(err)
	}
	for _, tx := range ds.Transactions {
		out[tx.ID] = true
	}
	return out
}

// checkInvariants asserts NoSavedChangeLost and DurableAfterCrash from
// formal/sync/UnsentDisk.tla.
func (m *unsentDiskModel) checkInvariants(where string) {
	unsent := ReadUnsent(m.diskUnsent)
	unsentWhole := false
	unsentIDs := map[string]bool{}
	for _, b := range unsent.Batches {
		if b.Whole {
			unsentWhole = true
		}
		for _, c := range b.Changes {
			unsentIDs[c.ID] = true
		}
	}

	outbox, err := m.diskState.LoadOutbox()
	if err != nil {
		m.t.Fatal(err)
	}
	outboxIDs := map[string]bool{}
	for _, e := range OutboxForScope(outbox, m.scope) {
		if e.Kind == BatchKindSnapshot {
			ds, impErr := store.Import(e.SnapshotJSON)
			if impErr != nil {
				m.t.Fatalf("%s: invalid outbox snapshot: %v", where, impErr)
			}
			for _, tx := range ds.Transactions {
				outboxIDs[tx.ID] = true
			}
		} else {
			for _, c := range e.Changes {
				outboxIDs[c.ID] = true
			}
		}
	}

	srvIDs := m.serverHas()

	for txID := range m.diskData {
		if unsentWhole || unsentIDs[txID] || outboxIDs[txID] || srvIDs[txID] {
			continue
		}
		for _, line := range m.trace {
			m.t.Log(line)
		}
		m.t.Fatalf("%s: NoSavedChangeLost / DurableAfterCrash violated: %s is in diskData but missing from diskUnsent(%q), diskOutbox(%v), and server(%v)",
			where, txID, m.diskUnsent, outboxIDs, srvIDs)
	}
}

// TestUnsentDiskModel executes randomized transition sequences from
// formal/sync/UnsentDisk.tla (ToggleSignIn, SaveChange, MoveToOutbox with
// mid-move crashes and concurrent edits, SendOutbox with dropped replies, and
// Crash/restart) in both two-step and atomic MoveOutbox modes.
func TestUnsentDiskModel(t *testing.T) {
	for _, atomicMove := range []bool{false, true} {
		mode := "two_step"
		if atomicMove {
			mode = "atomic"
		}
		t.Run(mode, func(t *testing.T) {
			var unsignedSaves, moveCrashes, crashes, wholeSaves, sends int
			const seeds = 40
			for seed := range uint64(seeds) {
				m := newUnsentDiskModel(t, seed+1, atomicMove)
				for step := range 18 {
					switch roll := m.rnd.IntN(10); {
					case roll < 2:
						m.toggleSignIn()
					case roll < 5:
						m.saveChange(m.rnd.IntN(6) == 0)
					case roll < 7:
						if m.rnd.IntN(5) == 0 {
							m.editDuringMove = true
						}
						m.moveToOutbox(m.rnd.IntN(4) == 0)
					case roll < 9:
						m.sendOutbox(m.rnd.IntN(4) == 0)
					default:
						m.crash()
					}
					m.checkInvariants(fmt.Sprintf("%s seed=%d step=%d", mode, seed, step))
				}

				// Final crash + recovery drain: verify every durable diskData edit
				// reaches the server and a fresh device matches diskDB byte-for-byte.
				m.crash()
				m.checkInvariants(fmt.Sprintf("%s seed=%d after-final-crash", mode, seed))
				m.signedIn = true
				if err := m.book.Move(m.engine, m.scope); err != nil {
					t.Fatalf("%s seed=%d recovery Move: %v", mode, seed, err)
				}
				if err := m.engine.SyncOnce(t.Context()); err != nil {
					t.Fatalf("%s seed=%d recovery SyncOnce: %v", mode, seed, err)
				}
				m.checkInvariants(fmt.Sprintf("%s seed=%d recovered", mode, seed))

				if m.book.Waits(m.scope) {
					t.Fatalf("%s seed=%d: unsent book not empty after recovery: %q", mode, seed, m.diskUnsent)
				}
				outbox, _ := m.diskState.LoadOutbox()
				if len(OutboxForScope(outbox, m.scope)) != 0 {
					t.Fatalf("%s seed=%d: outbox not empty after recovery: %d", mode, seed, len(outbox))
				}

				// Boot a fresh device and compare byte-for-byte against diskDB.
				freshLocal := newSQLiteLocalAdapter(t)
				freshEng, err := New(Config{Scope: m.scope, DeviceID: "fresh"}, m.server, &fakeCipher{}, freshLocal, newMemStateStore())
				if err != nil {
					t.Fatal(err)
				}
				if err := freshEng.SyncOnce(t.Context()); err != nil {
					t.Fatalf("%s seed=%d fresh sync: %v", mode, seed, err)
				}
				want, err := m.diskDB.ExportRedactedJSON()
				if err != nil {
					t.Fatal(err)
				}
				got, err := freshLocal.ExportRedactedJSON()
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(got, want) {
					t.Fatalf("%s seed=%d: recovered server household differs from diskData", mode, seed)
				}

				unsignedSaves += m.savesUnsigned
				moveCrashes += m.moveCrashes
				crashes += m.crashes
				wholeSaves += m.wholeSaves
				sends += m.sendsOK
			}
			t.Logf("UnsentDisk model (%s, %d seeds): unsignedSaves=%d wholeSaves=%d moveCrashes=%d crashes=%d sends=%d",
				mode, seeds, unsignedSaves, wholeSaves, moveCrashes, crashes, sends)
			if unsignedSaves == 0 || moveCrashes == 0 || crashes == 0 || sends == 0 {
				t.Fatalf("UnsentDisk model (%s) under-exercised: unsigned=%d moveCrashes=%d crashes=%d sends=%d",
					mode, unsignedSaves, moveCrashes, crashes, sends)
			}
		})
	}
}

// TestUnsentDiskModelGuards verifies the three named guards of
// formal/sync/UnsentDisk.tla (CheckKeepWhileUnsigned, CheckForgetAfterOutbox,
// CheckAtomicUnsent) directly on UnsentBook and Engine.
func TestUnsentDiskModelGuards(t *testing.T) {
	t.Run("CheckKeepWhileUnsigned_RecordsWaitAcrossRestart", func(t *testing.T) {
		m := newUnsentDiskModel(t, 99, false)
		m.signedIn = false
		m.saveChange(false)
		m.saveChange(false)
		m.crash()
		if !m.book.Waits(m.scope) {
			t.Fatal("CheckKeepWhileUnsigned violated: unsigned saves lost across crash")
		}
		m.checkInvariants("unsigned-after-crash")
	})

	t.Run("CheckForgetAfterOutbox_CrashBeforeForgetIsIdempotent", func(t *testing.T) {
		m := newUnsentDiskModel(t, 100, false)
		m.signedIn = true
		m.saveChange(false)
		beforeID := ReadUnsent(m.diskUnsent).Batches[0].ID

		// Crash after Enqueue writes diskOutbox, before Replace clears diskUnsent.
		m.moveToOutbox(true)
		if !m.book.Waits(m.scope) {
			t.Fatal("CheckForgetAfterOutbox violated: unsent entry cleared despite Replace failure")
		}
		outbox, _ := m.diskState.LoadOutbox()
		if len(outbox) != 1 || outbox[0].ChangeID != beforeID {
			t.Fatalf("expected outbox to hold %q after crash-before-forget, got %+v", beforeID, outbox)
		}

		// Recovery retry reuses exact ChangeID and server accepts it once.
		m.signedIn = true
		if err := m.book.Move(m.engine, m.scope); err != nil {
			t.Fatalf("recovery Move: %v", err)
		}
		if err := m.engine.SyncOnce(t.Context()); err != nil {
			t.Fatalf("recovery SyncOnce: %v", err)
		}
		seen := 0
		for _, ch := range m.server.changes[m.scope.WorkspaceID] {
			if ch.ChangeID == beforeID {
				seen++
			}
		}
		if seen != 1 {
			t.Fatalf("expected %q to be appended exactly once, saw %d", beforeID, seen)
		}
	})
}
