// SPDX-License-Identifier: MIT

package syncengine

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

const manyPayments = 3000

// payments puts so many payments into a household that they are larger than the server takes as one change.
func payments(t *testing.T, db *store.SQLiteStore, prefix string) {
	t.Helper()
	for i := range manyPayments {
		if err := db.PutTransaction(domain.Transaction{
			ID: fmt.Sprintf("%s-%d", prefix, i), AccountID: "acc-1", CategoryID: "cat-1",
			Date: time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC), Amount: money.New(int64(-100-i), "USD"),
			Payee: "A shop", Desc: strings.Repeat("what was bought there ", 15),
		}); err != nil {
			t.Fatal(err)
		}
	}
}

func packDevice(t *testing.T, name string, server Transport) (*Engine, *sqliteLocalAdapter, *memStateStore) {
	t.Helper()
	scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-1"}
	local, state := newSQLiteLocalAdapter(t), newMemStateStore()
	e, err := New(Config{Scope: scope, DeviceID: name}, server, &fakeCipher{}, local, state)
	if err != nil {
		t.Fatal(err)
	}
	return e, local, state
}

// A household of a few years is larger than one change may be. It still gets to the other devices.
func TestALargeHouseholdIsSentTheFirstTime(t *testing.T) {
	ctx, server := context.Background(), newMemBlobSyncServer()
	a, localA, _ := packDevice(t, "dev-a", server)
	seedHousehold(t, localA.db)
	payments(t, localA.db, "old")
	b, localB, _ := packDevice(t, "dev-b", server)
	for _, e := range []*Engine{a, b} {
		if err := e.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
	}
	checkBought(t, localB, "tx-1", "old-0", fmt.Sprintf("old-%d", manyPayments-1))
	buy(t, localB, b, "later")
	for _, e := range []*Engine{b, a} {
		if err := e.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
	}
	checkBought(t, localA, "later")
}

// An import of thousands of payments is one entry that waits. It goes in parts, which arrive together. A
// second try after a lost answer sends the same parts.
func TestALargeImportIsSentInParts(t *testing.T) {
	ctx, server := context.Background(), newMemBlobSyncServer()
	a, localA, stateA := packDevice(t, "dev-a", server)
	seedHousehold(t, localA.db)
	b, localB, _ := packDevice(t, "dev-b", server)
	for _, e := range []*Engine{a, b} {
		if err := e.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
	}

	before, err := localA.db.ChangeCursor()
	if err != nil {
		t.Fatal(err)
	}
	payments(t, localA.db, "new")
	_, changes, err := localA.db.ChangesSince(before) // as the app asks for them, which is without a limit
	if err != nil {
		t.Fatal(err)
	}
	if err := a.EnqueueRecords("import", changes); err != nil {
		t.Fatal(err)
	}
	server.dropReply = true
	if err := a.SyncOnce(ctx); err == nil {
		t.Fatal("the answer was not lost")
	}
	sent := len(server.changes["ws-1"])
	if sent < 3 {
		t.Fatalf("the import went as %d change", sent-1)
	}
	for _, e := range []*Engine{a, b} {
		if err := e.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if again := len(server.changes["ws-1"]); again != sent {
		t.Errorf("the second try added %d changes", again-sent)
	}
	if waiting, _ := stateA.LoadOutbox(); len(waiting) != 0 {
		t.Errorf("%d changes still wait", len(waiting))
	}
	for i := range manyPayments {
		if _, ok, err := localB.db.GetTransaction(fmt.Sprintf("new-%d", i)); err != nil || !ok {
			t.Fatalf("payment %d did not arrive (%v)", i, err)
		}
	}
}

// Two devices send their household for the first time. The one that comes second must not replace what it
// has not seen.
func TestAWholeHouseholdDoesNotReplaceWhatItHasNotSeen(t *testing.T) {
	ctx, mem := context.Background(), newMemBlobSyncServer()
	first, localFirst, _ := packDevice(t, "dev-first", mem)
	seedHousehold(t, localFirst.db)
	if err := localFirst.db.PutTransaction(domain.Transaction{ID: "only-first", AccountID: "acc-1", CategoryID: "cat-1",
		Date: time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC), Amount: money.New(-900, "USD"), Payee: "Baker", Desc: "Bread"}); err != nil {
		t.Fatal(err)
	}
	server := &busyServer{memBlobSyncServer: mem}
	second, localSecond, stateSecond := packDevice(t, "dev-second", server)
	seedHousehold(t, localSecond.db)
	server.between = func() {
		if err := first.SyncOnce(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if err := second.SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	conflict, err := stateSecond.LoadConflict(conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-1"})
	if err != nil {
		t.Fatal(err)
	}
	if conflict == nil {
		checkBought(t, localSecond, "only-first")
	}

	newcomer, localNew, _ := packDevice(t, "dev-new", mem)
	if err := newcomer.SyncOnce(ctx); err != nil {
		t.Fatal(err)
	}
	checkBought(t, localNew, "only-first")
}
