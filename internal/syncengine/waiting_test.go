// SPDX-License-Identifier: MIT

package syncengine

import (
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// busyLocal is a device that has something to save first, as often as waits says.
type busyLocal struct {
	*sqliteLocalAdapter
	waits int
}

func (l *busyLocal) ApplyRemoteChanges(changes []store.RecordChange, units currency.Units) error {
	if l.waits > 0 {
		l.waits--
		return ErrLocalWaiting
	}
	return l.sqliteLocalAdapter.ApplyRemoteChanges(changes, units)
}

// The server took a change, but its answer was lost. Then changes of others have to wait for an edit
// of the same record. On the next try the device still knows that the first change was its own.
func TestOwnChangesStayKnownWhileOthersWait(t *testing.T) {
	server, e, local, state, scope := followers(t)
	busy := &busyLocal{sqliteLocalAdapter: local}
	e.local = busy
	if err := e.SyncOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	buy(t, local, e, "tx-own")
	server.dropReply = true
	if err := e.SyncOnce(t.Context()); err == nil {
		t.Fatal("the answer was not lost")
	}
	other := newSQLiteLocalAdapter(t)
	third, err := New(Config{Scope: scope, DeviceID: "dev-c", SnapshotInterval: 1000}, server, &fakeCipher{}, other, newMemStateStore())
	if err != nil {
		t.Fatal(err)
	}
	if err := third.SyncOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	buy(t, other, third, "tx-other")
	if err := third.SyncOnce(t.Context()); err != nil {
		t.Fatal(err)
	}

	busy.waits = 1
	if err := e.SyncOnce(t.Context()); !errors.Is(err, ErrLocalWaiting) {
		t.Fatalf("got %v, want it to wait", err)
	}
	edit := captureDelta(t, local.db, func() {
		if err := local.db.PutTransaction(domain.Transaction{
			ID: "tx-own", AccountID: "acc-1", CategoryID: "cat-1", Payee: "tx-own", Desc: "tx-own",
			Date: time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC), Amount: money.New(-900, "USD"),
		}); err != nil {
			t.Fatal(err)
		}
	})
	if err := e.EnqueueRecords("change-edit", edit); err != nil {
		t.Fatal(err)
	}
	if err := e.SyncOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if conflict, _ := state.LoadConflict(scope); conflict != nil {
		t.Fatalf("the device is in conflict with itself: %v", conflict.CollidingKeys)
	}
	if err := third.SyncOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	checkBought(t, local, "tx-other")
	for _, l := range []*sqliteLocalAdapter{local, other} {
		if got, ok, _ := l.db.GetTransaction("tx-own"); !ok || got.Amount.Amount != -900 {
			t.Errorf("tx-own is %d, want the edit", got.Amount.Amount)
		}
	}
	if outbox, _ := state.LoadOutbox(); len(outbox) != 0 {
		t.Errorf("%d changes still wait", len(outbox))
	}
}
