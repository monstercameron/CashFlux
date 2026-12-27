// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine"
)

func seedReviewHouseholdWithSpare(t *testing.T) []byte {
	t.Helper()
	ds, err := store.Import(seedReviewHousehold(t, 60, 0))
	if err != nil {
		t.Fatal(err)
	}
	ds.Accounts = append(ds.Accounts, edgeAccount("spare", "Spare", 0))
	raw, err := store.Export(ds)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func reviewHasAccount(ds store.Dataset, id string) bool {
	return slices.ContainsFunc(ds.Accounts, func(a domain.Account) bool { return a.ID == id })
}

func reviewHasTx(ds store.Dataset, id string) bool {
	return slices.ContainsFunc(ds.Transactions, func(tx domain.Transaction) bool { return tx.ID == id })
}

func pruneServerChangeLog(t *testing.T, ctx context.Context, srvDir string, writer *reviewDevice) {
	t.Helper()
	var dbFile string
	_ = filepath.WalkDir(srvDir, func(p string, e os.DirEntry, err error) error {
		if err == nil && filepath.Base(p) == "r2-server.db" {
			dbFile = p
		}
		return nil
	})
	if dbFile == "" {
		t.Fatal("could not locate r2-server.db")
	}
	db, err := sql.Open("sqlite3", "file:"+filepath.ToSlash(dbFile)+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE change_log SET created_at='2026-01-01T00:00:00.000000000Z'`); err != nil {
		t.Fatal(err)
	}
	// Advance past snapshot cadence so the server trims the aged change log.
	for k := range 135 {
		writer.editNote(ctx, "x00055", fmt.Sprintf("n%d", k))
		writer.sync(ctx)
	}
	var least int
	if err := db.QueryRow(`SELECT COALESCE(MIN(seq),0) FROM change_log`).Scan(&least); err != nil {
		t.Fatal(err)
	}
	if least <= 2 {
		t.Fatalf("expected server change_log to be pruned, MIN(seq)=%d", least)
	}
}

// M1(a): When a phone is offline past the server's 30-day log retention and the server trims its
// change log, RenewConflict must keep this device's waiting changes so Combine both still protects
// an account used offline and keeps a dropped bulk change whole.
func TestM1RenewConflictAfterPrunedServerLogKeepsPendingChanges(t *testing.T) {
	t.Run("removed-account-used-offline", func(t *testing.T) {
		r2WithTimeout(t, 120*time.Second, func(ctx context.Context) {
			srvDir := filepath.Dir(t.TempDir())
			devs := reviewCluster(t, ctx, "m1a-acct", seedReviewHouseholdWithSpare(t))
			a, b := devs[0], devs[1]

			if _, err := a.host.Accounts.Remove(ctx, "spare"); err != nil {
				t.Fatal(err)
			}
			a.sync(ctx)

			amt := money.New(555, "USD")
			if _, err := b.host.Transactions.Add(ctx, transactions.Draft{
				ID: "pacc", Amount: &amt, Payee: "New pacc", CategoryID: "c2", AccountID: "spare", Day: reviewDay(0),
			}); err != nil {
				t.Fatal(err)
			}

			pruneServerChangeLog(t, ctx, srvDir, a)

			if st := b.sync(ctx); st != settings.SyncConflict {
				t.Fatalf("expected conflict on B after pruned log, got %s", st)
			}
			if err := b.combine(ctx); err != nil {
				t.Fatalf("combine B: %v", err)
			}
			reviewSettleAll(ctx, a, b)
			assertReviewSame(t, a, b)

			ds := b.data()
			if !reviewHasAccount(ds, "spare") {
				t.Fatalf("account spare was deleted while payment pacc still uses it")
			}
			if !reviewHasTx(ds, "pacc") {
				t.Fatalf("payment pacc disappeared")
			}
		})
	})

	t.Run("dropped-bulk-stays-whole", func(t *testing.T) {
		r2WithTimeout(t, 120*time.Second, func(ctx context.Context) {
			srvDir := filepath.Dir(t.TempDir())
			devs := reviewCluster(t, ctx, "m1a-bulk", seedReviewHouseholdWithSpare(t), "c")
			a, b, c := devs[0], devs[1], devs[2]

			a.bulkTag(ctx, 0, 10, "trip1")
			c.editNote(ctx, "x00003", "c")
			a.sync(ctx)
			b.sync(ctx)
			if st := c.sync(ctx); st != settings.SyncConflict {
				t.Fatalf("expected conflict on C, got %s", st)
			}
			if err := c.combine(ctx); err != nil {
				t.Fatal(err)
			}
			a.sync(ctx)
			b.editNote(ctx, "x00004", "b")

			pruneServerChangeLog(t, ctx, srvDir, a)

			if st := b.sync(ctx); st != settings.SyncConflict {
				t.Fatalf("expected conflict on B, got %s", st)
			}
			if err := b.combine(ctx); err != nil {
				t.Fatal(err)
			}
			reviewSettleAll(ctx, a, b, c)
			assertReviewSame(t, a, b, c)

			if n := taggedCount(b.data(), "trip1"); n != 0 && n != 10 {
				t.Fatalf("bulk tag trip1 on %d of 10 transactions, want 0 or 10", n)
			}
		})
	})
}

// M1(b): When ResolveHere ("Keep this device's") is refused because the other device moved on,
// the outbox snapshot must keep this device's waiting changes so a subsequent Combine both still
// knows what this device changed (keeping a used account and keeping dropped bulk edits whole).
func TestM1RefusedKeepLocalFollowedByCombineKeepsPendingChanges(t *testing.T) {
	t.Run("removed-account-used-offline", func(t *testing.T) {
		r2WithTimeout(t, 90*time.Second, func(ctx context.Context) {
			devs := reviewCluster(t, ctx, "m1b-acct", seedReviewHouseholdWithSpare(t))
			a, b := devs[0], devs[1]

			if _, err := a.host.Accounts.Remove(ctx, "spare"); err != nil {
				t.Fatal(err)
			}
			a.sync(ctx)

			amt := money.New(555, "USD")
			if _, err := b.host.Transactions.Add(ctx, transactions.Draft{
				ID: "pacc", Amount: &amt, Payee: "New pacc", CategoryID: "c2", AccountID: "spare", Day: reviewDay(0),
			}); err != nil {
				t.Fatal(err)
			}
			if st := b.sync(ctx); st != settings.SyncConflict {
				t.Fatalf("expected conflict on B, got %s", st)
			}
			// A moves on so B's KeepLocal is refused and re-enters conflict.
			a.editNote(ctx, "x00002", "a goes on")
			a.sync(ctx)

			c1, err := b.syncer.Conflict(ctx)
			b.must("conflict B 1", err)
			_ = b.syncer.Resolve(ctx, c1.ID, settings.ResolveHere)
			if st := b.sync(ctx); st != settings.SyncConflict {
				t.Fatalf("expected conflict on B after refused KeepLocal, got %s", st)
			}
			c2, err := b.syncer.Conflict(ctx)
			b.must("conflict B 2", err)
			if !slices.ContainsFunc(c2.CombineDrops, func(d settings.DroppedChange) bool { return d.Kind == "kept-account" }) {
				t.Fatalf("drawer after refused KeepLocal must still name kept-account, got %+v", c2.CombineDrops)
			}
			if err := b.combine(ctx); err != nil {
				t.Fatalf("combine B: %v", err)
			}
			reviewSettleAll(ctx, a, b)
			assertReviewSame(t, a, b)

			ds := b.data()
			if !reviewHasAccount(ds, "spare") {
				t.Fatalf("account spare was deleted while payment pacc still uses it")
			}
			if !reviewHasTx(ds, "pacc") {
				t.Fatalf("payment pacc disappeared")
			}
		})
	})

	t.Run("whole-copy-merge-without-pending-still-keeps-used-account", func(t *testing.T) {
		r2WithTimeout(t, 60*time.Second, func(ctx context.Context) {
			devs := reviewCluster(t, ctx, "m1-whole", seedReviewHouseholdWithSpare(t))
			a, b := devs[0], devs[1]

			if _, err := a.host.Accounts.Remove(ctx, "spare"); err != nil {
				t.Fatal(err)
			}
			amt := money.New(555, "USD")
			if _, err := b.host.Transactions.Add(ctx, transactions.Draft{
				ID: "pacc", Amount: &amt, Payee: "New pacc", CategoryID: "c2", AccountID: "spare", Day: reviewDay(0),
			}); err != nil {
				t.Fatal(err)
			}

			aRaw, err := a.app.ExportJSON()
			a.must("export A", err)
			bRaw, err := b.app.ExportJSON()
			b.must("export B", err)

			// Whole-copy merge with nil pending changes in both directions must keep spare.
			for _, tc := range []struct {
				name        string
				local, srv  []byte
			}{
				{"user-local", bRaw, aRaw},
				{"remover-local", aRaw, bRaw},
			} {
				mergedRaw, summary, err := syncengine.MergeDatasets(tc.local, tc.srv, nil, nil, syncengine.PreferLocal)
				if err != nil {
					t.Fatalf("%s merge: %v", tc.name, err)
				}
				merged, err := store.Import(mergedRaw)
				if err != nil {
					t.Fatal(err)
				}
				if !reviewHasAccount(merged, "spare") {
					t.Fatalf("%s: account spare deleted in whole-copy merge while pacc uses it", tc.name)
				}
				if !reviewHasTx(merged, "pacc") {
					t.Fatalf("%s: payment pacc dropped in whole-copy merge", tc.name)
				}
				if len(summary.Dropped) != 1 || summary.Dropped[0].Command != "accounts.remove" {
					t.Fatalf("%s: expected accounts.remove dropped, got %+v", tc.name, summary.Dropped)
				}
			}
		})
	})
}
