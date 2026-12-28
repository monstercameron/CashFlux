// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine"
	"github.com/monstercameron/CashFlux/internal/transfer"
	"github.com/monstercameron/CashFlux/internal/txntemplate"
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

// removeOffline removes a payment on a device that then changes a note as well, so that a question
// about the note comes up while the removal still waits.
func removeOffline(ctx context.Context, d *reviewDevice, id, note string) {
	d.t.Helper()
	form, err := d.host.Transactions.Form(ctx, id, transactions.Seed{})
	d.must("form", err)
	_, err = d.host.Transactions.Remove(ctx, []transactions.Ref{{ID: id, Stamp: form.Edit.Stamp}})
	d.must("remove "+id, err)
	d.editNote(ctx, note, d.devID)
}

// A payment that was removed on a device stays removed after Combine both, however the question came to
// be asked.
func TestM1ARemovedPaymentStaysRemoved(t *testing.T) {
	for name, meanwhile := range map[string]func(ctx context.Context, srvDir string, a, b *reviewDevice){
		"after the server cleared its log": func(ctx context.Context, srvDir string, a, b *reviewDevice) {
			pruneServerChangeLog(a.t, ctx, srvDir, a)
		},
		"after a question that the server cleared its log behind": func(ctx context.Context, srvDir string, a, b *reviewDevice) {
			b.sync(ctx)
			pruneServerChangeLog(a.t, ctx, srvDir, a)
		},
		"after a refused choice for this device": func(ctx context.Context, _ string, a, b *reviewDevice) {
			b.sync(ctx)
			conflict, err := b.syncer.Conflict(ctx)
			b.must("conflict", err)
			a.editNote(ctx, "x00004", "a goes on")
			a.sync(ctx)
			_ = b.syncer.Resolve(ctx, conflict.ID, settings.ResolveHere)
		},
	} {
		t.Run(name, func(t *testing.T) {
			r2WithTimeout(t, 120*time.Second, func(ctx context.Context) {
				srvDir := filepath.Dir(t.TempDir())
				devs := reviewCluster(t, ctx, "m1-removed", seedReviewHouseholdWithSpare(t))
				a, b := devs[0], devs[1]
				a.editNote(ctx, "x00003", "a")
				a.sync(ctx)
				removeOffline(ctx, b, "x00007", "x00003")
				meanwhile(ctx, srvDir, a, b)
				if st := b.sync(ctx); st != settings.SyncConflict {
					t.Fatalf("expected a conflict on B, got %s", st)
				}
				b.must("combine", b.combine(ctx))
				reviewSettleAll(ctx, a, b)
				assertReviewSame(t, a, b)
				if reviewHasTx(a.data(), "x00007") {
					t.Error("the payment that was removed is back")
				}
			})
		})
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
				name       string
				local, srv []byte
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

func seedReviewHouseholdWithAutopost(t *testing.T) []byte {
	t.Helper()
	ds, err := store.Import(seedReviewHouseholdWithSpare(t))
	if err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		ds.Recurring = append(ds.Recurring, domain.Recurring{
			ID: fmt.Sprintf("auto%d", i), Label: fmt.Sprintf("Auto %d", i),
			AccountID: "chk", CategoryID: "c1", Autopost: true,
			Amount: money.New(-int64(1200+i), "USD"), Cadence: domain.CadenceWeekly, NextDue: reviewDay(9 - i),
		})
	}
	if ds.KV == nil {
		ds.KV = map[string]string{}
	}
	ds.KV[bills.PaidKey] = `{"recurring:old|2026-01-01":1767225600}`
	raw, err := store.Export(ds)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func assertReviewPaidMarksMatchPayments(t *testing.T, ds store.Dataset) {
	t.Helper()
	txs := make(map[string]bool, len(ds.Transactions))
	for _, tx := range ds.Transactions {
		txs[tx.ID] = true
	}
	var paid map[string]json.RawMessage
	_ = json.Unmarshal([]byte(ds.KV[bills.PaidKey]), &paid)
	for k := range paid {
		if !strings.HasPrefix(k, "recurring:") || strings.HasPrefix(k, "recurring:old|") {
			continue
		}
		rest := strings.TrimPrefix(k, "recurring:")
		id, dayStr, ok := strings.Cut(rest, "|")
		if !ok {
			continue
		}
		due, err := time.Parse("2006-01-02", dayStr)
		if err != nil {
			continue
		}
		txID := transfer.RowID(bills.BookingID(id, due), "transaction")
		if !txs[txID] {
			t.Fatalf("bill %s due %s is marked paid without its payment transaction (paid=%s)", id, dayStr, ds.KV[bills.PaidKey])
		}
	}
}

// assertReviewPaymentsAreMarked is the other direction: every payment that a bill was booked with
// marks its due date as paid.
func assertReviewPaymentsAreMarked(t *testing.T, ds store.Dataset) {
	t.Helper()
	var paid map[string]json.RawMessage
	_ = json.Unmarshal([]byte(ds.KV[bills.PaidKey]), &paid)
	txs := make(map[string]bool, len(ds.Transactions))
	for _, tx := range ds.Transactions {
		txs[tx.ID] = true
	}
	for _, r := range ds.Recurring {
		for back := -30; back <= 30; back++ {
			due := reviewDay(back)
			if !txs[transfer.RowID(bills.BookingID(r.ID, due), "transaction")] {
				continue
			}
			if _, ok := paid["recurring:"+r.ID+"|"+due.Format("2006-01-02")]; !ok {
				t.Errorf("bill %s due %s has a payment but is not marked as paid", r.ID, due.Format("2006-01-02"))
			}
		}
	}
}

// Bills that another device's choice took away come back whole or not at all. When this device has
// cleared the values of that command, nobody knows which paid marks belong to it, so Combine both may
// not bring its payments back.
func TestM2ClearedCommandDroppedElsewhereDoesNotReturnWithoutItsMarks(t *testing.T) {
	r2WithTimeout(t, 90*time.Second, func(ctx context.Context) {
		var jump atomic.Int64
		clock := func() time.Time { return testNow().Add(time.Duration(jump.Load())) }
		srv := newR2ServerWay(t, false)
		boot := func(name string) *r2Device {
			d := bootR2Device(t, ctx, srv, "m2s-"+name, r2BootOpts{setPasscode: true})
			d.app.SetClock(clock)
			return d
		}
		aDev := boot("a")
		if err := aDev.app.ImportJSON(seedReviewHouseholdWithAutopost(t)); err != nil {
			t.Fatal(err)
		}
		aDev.signInAndStart(ctx, srv, "m2s", true, "")
		wsID := r2ServerWorkspaceID(t, ctx, aDev)
		bDev, cDev := boot("b"), boot("c")
		bDev.signInAndStart(ctx, srv, "m2s", false, wsID)
		cDev.signInAndStart(ctx, srv, "m2s", false, wsID)
		a, b, c := wrapReviewDevice(t, aDev), wrapReviewDevice(t, bDev), wrapReviewDevice(t, cDev)
		reviewSettleAll(ctx, a, b, c)

		// A posts the bills, C receives them. B paid one by hand and posted the others while it was
		// offline, and its whole copy replaces A's.
		_, err := a.host.Recurring.PostDue(ctx)
		a.must("post", err)
		a.editNote(ctx, "x00005", "a")
		a.sync(ctx)
		c.sync(ctx)
		_, err = b.host.Recurring.Pay(ctx, recurring.Payment{ID: "auto0", Due: reviewDay(9)})
		b.must("pay", err)
		_, err = b.host.Recurring.PostDue(ctx)
		b.must("post", err)
		if st := b.sync(ctx); st != settings.SyncConflict {
			t.Fatalf("B = %s, want a conflict", st)
		}
		conf, err := b.syncer.Conflict(ctx)
		b.must("conflict B", err)
		b.must("keep B's copy", b.syncer.Resolve(ctx, conf.ID, settings.ResolveHere))

		// C hears of it only after it has cleared old values, and after it renamed one of those bills.
		jump.Add(int64(100 * 24 * time.Hour))
		_, err = c.host.Kernel.TrimHistory(ctx)
		c.must("trim", err)
		form, err := c.host.Recurring.Form(ctx, "auto0")
		c.must("form", err)
		form.Name = "Auto, C"
		_, err = c.host.Recurring.Edit(ctx, form)
		c.must("rename the bill", err)
		c.editNote(ctx, "x00007", "C only")
		if st := c.sync(ctx); st != settings.SyncConflict {
			t.Fatalf("C = %s, want a conflict", st)
		}
		c.must("combine C", c.combine(ctx))
		reviewSettleAll(ctx, a, b, c)
		assertReviewSame(t, a, b, c)
		assertReviewPaidMarksMatchPayments(t, c.data())
		assertReviewPaymentsAreMarked(t, c.data())
		if got := txnNote(c.data(), "x00007"); got != "C only" {
			t.Errorf("C's unrelated note = %q, want it kept", got)
		}
	})
}

// M2: History housekeeping (90d/20MB/12m) is device-local, never enters outbox or causes conflicts,
// Combine both never drops a command without values (the side WITH values gives way), and if both
// sides lack values Combine both is blocked cleanly instead of guessing.
func TestM2HistoryHousekeepingAndOldHistoryCombineRules(t *testing.T) {
	t.Run("trim-history-is-never-sent-to-other-devices", func(t *testing.T) {
		now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
		e := auditlog.Entry{
			ID: "old-1", At: now.AddDate(0, -4, 0), Command: "transactions.edit", Action: "updated",
			Changes: auditlog.Changes{{Table: "transactions", ID: "x1", Before: "a", After: "b", Fields: []auditlog.FieldValues{{Key: "note", Before: json.RawMessage(`"a"`), After: json.RawMessage(`"b"`)}}}},
		}
		rawBefore, _ := json.Marshal(e)
		rawPruned, _ := json.Marshal(e.WithoutValues())
		out := appstate.ChangesForOthers([]store.RecordChange{
			{Table: "audit_log", ID: e.ID, Before: rawBefore, After: rawPruned},
			{Table: "audit_log", ID: "very-old", Before: rawBefore, After: nil},
		})
		if len(out) != 0 {
			t.Fatalf("ChangesForOthers leaked TrimHistory housekeeping changes: %+v", out)
		}
	})

	t.Run("side-with-values-gives-way-to-pruned-side-without-leaving-paid-marks", func(t *testing.T) {
		r2WithTimeout(t, 90*time.Second, func(ctx context.Context) {
			var jump atomic.Int64
			clock := func() time.Time { return testNow().Add(time.Duration(jump.Load())) }
			srv := newR2ServerWay(t, false)
			aDev := bootR2Device(t, ctx, srv, "m2c-a", r2BootOpts{setPasscode: true})
			aDev.app.SetClock(clock)
			if err := aDev.app.ImportJSON(seedReviewHouseholdWithAutopost(t)); err != nil {
				t.Fatal(err)
			}
			aDev.signInAndStart(ctx, srv, "m2c", true, "")
			wsID := r2ServerWorkspaceID(t, ctx, aDev)
			bDev := bootR2Device(t, ctx, srv, "m2c-b", r2BootOpts{setPasscode: true})
			bDev.app.SetClock(clock)
			bDev.signInAndStart(ctx, srv, "m2c", false, wsID)
			cDev := bootR2Device(t, ctx, srv, "m2c-c", r2BootOpts{setPasscode: true})
			cDev.app.SetClock(clock)
			cDev.signInAndStart(ctx, srv, "m2c", false, wsID)
			a, b, c := wrapReviewDevice(t, aDev), wrapReviewDevice(t, bDev), wrapReviewDevice(t, cDev)
			reviewSettleAll(ctx, a, b, c)

			// A posts 6 due bills and syncs to C. B, offline, pays 1 of them.
			if _, err := a.host.Recurring.PostDue(ctx); err != nil {
				t.Fatal(err)
			}
			a.sync(ctx)
			c.sync(ctx)
			if _, err := b.host.Recurring.Pay(ctx, recurring.Payment{ID: "auto0", Due: reviewDay(9)}); err != nil {
				t.Fatal(err)
			}

			// 100 days pass; A trims history (losing PostDue's field values), then settles an
			// unrelated conflict with C so the server holds A's pruned snapshot. B still has values.
			jump.Add(int64(100 * 24 * time.Hour))
			if _, err := a.host.Kernel.TrimHistory(ctx); err != nil {
				t.Fatal(err)
			}
			a.editNote(ctx, "x00005", "a-unrelated")
			c.editNote(ctx, "x00005", "c-unrelated")
			c.sync(ctx)
			if st := a.sync(ctx); st != settings.SyncConflict {
				t.Fatalf("expected unrelated conflict on A, got %s", st)
			}
			aConf, err := a.syncer.Conflict(ctx)
			a.must("conflict A", err)
			if err := a.syncer.Resolve(ctx, aConf.ID, settings.ResolveHere); err != nil {
				t.Fatalf("resolve A: %v", err)
			}
			c.sync(ctx)

			if st := b.sync(ctx); st != settings.SyncConflict {
				t.Fatalf("expected conflict on B, got %s", st)
			}
			conf, err := b.syncer.Conflict(ctx)
			b.must("conflict B", err)
			if conf.CombineBlocked {
				t.Fatalf("Combine should be available when B still has values")
			}
			if !slices.ContainsFunc(conf.CombineDrops, func(d settings.DroppedChange) bool { return d.Kind == "paid" }) {
				t.Fatalf("expected B's unpruned bill payment to give way and be named in preview, got %+v", conf.CombineDrops)
			}
			if err := b.combine(ctx); err != nil {
				t.Fatalf("combine B: %v", err)
			}
			reviewSettleAll(ctx, a, b, c)
			assertReviewSame(t, a, b, c)
			assertReviewPaidMarksMatchPayments(t, b.data())
		})
	})

	t.Run("both-sides-lacking-values-blocks-combine-safely", func(t *testing.T) {
		r2WithTimeout(t, 90*time.Second, func(ctx context.Context) {
			var jump atomic.Int64
			clock := func() time.Time { return testNow().Add(time.Duration(jump.Load())) }
			srv := newR2ServerWay(t, false)
			aDev := bootR2Device(t, ctx, srv, "m2d-a", r2BootOpts{setPasscode: true})
			aDev.app.SetClock(clock)
			if err := aDev.app.ImportJSON(seedReviewHouseholdWithAutopost(t)); err != nil {
				t.Fatal(err)
			}
			aDev.signInAndStart(ctx, srv, "m2d", true, "")
			wsID := r2ServerWorkspaceID(t, ctx, aDev)
			bDev := bootR2Device(t, ctx, srv, "m2d-b", r2BootOpts{setPasscode: true})
			bDev.app.SetClock(clock)
			bDev.signInAndStart(ctx, srv, "m2d", false, wsID)
			cDev := bootR2Device(t, ctx, srv, "m2d-c", r2BootOpts{setPasscode: true})
			cDev.app.SetClock(clock)
			cDev.signInAndStart(ctx, srv, "m2d", false, wsID)
			a, b, c := wrapReviewDevice(t, aDev), wrapReviewDevice(t, bDev), wrapReviewDevice(t, cDev)
			reviewSettleAll(ctx, a, b, c)

			if _, err := a.host.Recurring.PostDue(ctx); err != nil {
				t.Fatal(err)
			}
			a.sync(ctx)
			c.sync(ctx)
			if _, err := b.host.Recurring.Pay(ctx, recurring.Payment{ID: "auto0", Due: reviewDay(9)}); err != nil {
				t.Fatal(err)
			}

			// 100 days pass and BOTH A (on server snapshot) and B have pruned values.
			jump.Add(int64(100 * 24 * time.Hour))
			if _, err := a.host.Kernel.TrimHistory(ctx); err != nil {
				t.Fatal(err)
			}
			if _, err := b.host.Kernel.TrimHistory(ctx); err != nil {
				t.Fatal(err)
			}
			a.editNote(ctx, "x00005", "a-unrelated")
			c.editNote(ctx, "x00005", "c-unrelated")
			c.sync(ctx)
			if st := a.sync(ctx); st != settings.SyncConflict {
				t.Fatalf("expected unrelated conflict on A, got %s", st)
			}
			aConf, err := a.syncer.Conflict(ctx)
			a.must("conflict A", err)
			if err := a.syncer.Resolve(ctx, aConf.ID, settings.ResolveHere); err != nil {
				t.Fatalf("resolve A: %v", err)
			}
			c.sync(ctx)

			if st := b.sync(ctx); st != settings.SyncConflict {
				t.Fatalf("expected conflict on B, got %s", st)
			}
			conf, err := b.syncer.Conflict(ctx)
			b.must("conflict B", err)
			if !conf.CombineBlocked {
				t.Fatalf("expected CombineBlocked=true when both colliding sides lack history values")
			}
			if err := b.syncer.Resolve(ctx, conf.ID, settings.ResolveCombine); err == nil {
				t.Fatalf("expected ResolveCombine to be refused when CombineBlocked=true")
			}
			// Whole-copy resolution still settles cleanly with valid marks.
			if err := b.syncer.Resolve(ctx, conf.ID, settings.ResolveServer); err != nil {
				t.Fatalf("ResolveServer failed: %v", err)
			}
			reviewSettleAll(ctx, a, b, c)
			assertReviewSame(t, a, b, c)
			assertReviewPaidMarksMatchPayments(t, b.data())
		})
	})

	t.Run("trim-history-on-idle-device-causes-no-conflict", func(t *testing.T) {
		r2WithTimeout(t, 60*time.Second, func(ctx context.Context) {
			var jump atomic.Int64
			clock := func() time.Time { return testNow().Add(time.Duration(jump.Load())) }
			srv := newR2ServerWay(t, false)
			aDev := bootR2Device(t, ctx, srv, "m2a-a", r2BootOpts{setPasscode: true})
			aDev.app.SetClock(clock)
			if err := aDev.app.ImportJSON(seedReviewHouseholdWithAutopost(t)); err != nil {
				t.Fatal(err)
			}
			aDev.signInAndStart(ctx, srv, "m2a", true, "")
			bDev := bootR2Device(t, ctx, srv, "m2a-b", r2BootOpts{setPasscode: true})
			bDev.app.SetClock(clock)
			bDev.signInAndStart(ctx, srv, "m2a", false, r2ServerWorkspaceID(t, ctx, aDev))
			a, b := wrapReviewDevice(t, aDev), wrapReviewDevice(t, bDev)
			reviewSettleAll(ctx, a, b)

			a.editNote(ctx, "x00001", "old-edit")
			reviewSettleAll(ctx, a, b)

			jump.Add(int64(100 * 24 * time.Hour))
			if _, err := a.host.Kernel.TrimHistory(ctx); err != nil {
				t.Fatal(err)
			}
			if st := a.sync(ctx); st != settings.SyncDone {
				t.Fatalf("A sync after TrimHistory = %s, want done", st)
			}
			if st := b.sync(ctx); st != settings.SyncDone {
				t.Fatalf("B sync after A TrimHistory = %s, want done", st)
			}
			// B's copy of the audit entry must stay unpruned because A's TrimHistory never synced.
			for _, e := range b.data().AuditEntries {
				if e.Dropped {
					t.Fatalf("A's TrimHistory housekeeping leaked to B on entry %s", e.ID)
				}
			}
		})
	})
}

func importReviewCSV(t *testing.T, ctx context.Context, d *reviewDevice, docID, file string, rows int) kernel.Receipt {
	t.Helper()
	var b strings.Builder
	b.WriteString("Date,Description,Amount\n")
	for k := range rows {
		fmt.Fprintf(&b, "%s,SHOP %s %d,-%d.13\n", reviewDay(k/3+1).Format("01/02/2006"), file, k, 11+k)
	}
	if _, err := d.host.Documents.Read(ctx, docID, documents.File{Name: file + ".csv", AccountID: "chk", Data: []byte(b.String())}); err != nil {
		t.Fatal(err)
	}
	_, _ = d.host.Documents.FileRest(ctx, docID, "c1")
	rv, err := d.host.Documents.Review(ctx, docID)
	if err != nil {
		t.Fatal(err)
	}
	rec, err := d.host.Documents.Add(ctx, docID, rv.Stamp)
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

// M3: A remote snapshot that drops many records triggers a normal conflict (with question, diff
// list, and safety copies) instead of leaving the receiving device stuck in SyncFailed forever.
func TestM3DestructiveGuardEntersConflictAndRecovers(t *testing.T) {
	t.Run("choice-dropping-large-import-gives-normal-conflict-not-stuck-error", func(t *testing.T) {
		r2WithTimeout(t, 120*time.Second, func(ctx context.Context) {
			devs := reviewCluster(t, ctx, "m3-drop", seedReviewHouseholdWithSpare(t), "c")
			a, b, c := devs[0], devs[1], devs[2]

			b.editNote(ctx, "x00001", "b")
			a.editNote(ctx, "x00001", "a")
			importReviewCSV(t, ctx, a, "bank", "bank", 200)
			a.sync(ctx)
			c.sync(ctx) // C now holds the 200 imported payments.

			if st := b.sync(ctx); st != settings.SyncConflict {
				t.Fatalf("expected conflict on B, got %s", st)
			}
			bConf, err := b.syncer.Conflict(ctx)
			b.must("conflict B", err)
			if err := b.syncer.Resolve(ctx, bConf.ID, settings.ResolveHere); err != nil {
				t.Fatalf("resolve B here: %v", err)
			}

			// C receives B's snapshot dropping 200 payments: must enter SyncConflict, not SyncFailed.
			if st := c.sync(ctx); st != settings.SyncConflict {
				t.Fatalf("expected SyncConflict on C for destructive snapshot, got %s", st)
			}
			cConf, err := c.syncer.Conflict(ctx)
			c.must("conflict C", err)
			if cConf.ID == "" || len(cConf.Differences) == 0 {
				t.Fatalf("expected conflict ID and differences on C, got %+v", cConf)
			}
			if err := c.syncer.Resolve(ctx, cConf.ID, settings.ResolveServer); err != nil {
				t.Fatalf("resolve C server: %v", err)
			}
			// Safety copies of both sides must have been saved on C.
			safety, err := c.dev.Safety(ctx)
			c.must("safety C", err)
			if len(safety.Copies) == 0 {
				t.Fatalf("expected safety copies saved on C before resolving destructive conflict")
			}
			// A also settles cleanly (entering conflict or applying) and all 3 devices converge.
			for range 3 {
				for _, d := range []*reviewDevice{a, b, c} {
					if d.sync(ctx) == settings.SyncConflict {
						conf, err := d.syncer.Conflict(ctx)
						d.must("conflict", err)
						if err := d.syncer.Resolve(ctx, conf.ID, settings.ResolveServer); err != nil {
							t.Fatalf("resolve %s: %v", d.devID, err)
						}
					}
				}
			}
			assertReviewSame(t, a, b, c)
		})
	})

	t.Run("undo-of-large-import-applies-cleanly-without-conflict", func(t *testing.T) {
		r2WithTimeout(t, 90*time.Second, func(ctx context.Context) {
			devs := reviewCluster(t, ctx, "m3-undo", seedReviewHouseholdWithSpare(t), "c")
			a, b, c := devs[0], devs[1], devs[2]

			rec := importReviewCSV(t, ctx, a, "bank", "bank", 200)
			reviewSettleAll(ctx, a, b, c)
			if _, err := a.host.Kernel.Undo(ctx, rec); err != nil {
				t.Fatalf("undo import: %v", err)
			}
			reviewSettleAll(ctx, a, b, c)
			assertReviewSame(t, a, b, c)
		})
	})

	t.Run("device-edits-after-destructive-conflict-and-combines-cleanly", func(t *testing.T) {
		r2WithTimeout(t, 120*time.Second, func(ctx context.Context) {
			devs := reviewCluster(t, ctx, "m3-comb", seedReviewHouseholdWithSpare(t), "c")
			a, b, c := devs[0], devs[1], devs[2]

			b.editNote(ctx, "x00001", "b")
			a.editNote(ctx, "x00001", "a")
			importReviewCSV(t, ctx, a, "bank", "bank", 200)
			a.sync(ctx)
			c.sync(ctx)

			if st := b.sync(ctx); st != settings.SyncConflict {
				t.Fatalf("expected conflict on B, got %s", st)
			}
			bConf, err := b.syncer.Conflict(ctx)
			b.must("conflict B", err)
			if err := b.syncer.Resolve(ctx, bConf.ID, settings.ResolveHere); err != nil {
				t.Fatalf("resolve B here: %v", err)
			}
			if st := c.sync(ctx); st != settings.SyncConflict {
				t.Fatalf("expected SyncConflict on C, got %s", st)
			}
			c.editNote(ctx, "x00004", "c-goes-on")
			// Sync refreshes the open conflict after C's local edit before combining (M4).
			if st := c.sync(ctx); st != settings.SyncConflict {
				t.Fatalf("expected SyncConflict on C after local edit, got %s", st)
			}
			if err := c.combine(ctx); err != nil {
				t.Fatalf("combine C: %v", err)
			}
			for range 3 {
				for _, d := range []*reviewDevice{a, b, c} {
					if d.sync(ctx) == settings.SyncConflict {
						if err := d.combine(ctx); err != nil {
							t.Fatalf("combine %s: %v", d.devID, err)
						}
					}
				}
			}
			assertReviewSame(t, a, b, c)
		})
	})
}

// M4: While a conflict is open, syncing renews it with new remote changes; tapping Combine both
// compares the renewed drop list against what was shown (including "keeps everything") and refuses
// with kernel.ErrConflict if the list changed, saving the updated conflict without touching data.
func TestM4ConflictRenewsWhileOpenAndRefusesWhenDropListChanges(t *testing.T) {
	t.Run("open-conflict-renews-when-new-server-changes-arrive", func(t *testing.T) {
		r2WithTimeout(t, 90*time.Second, func(ctx context.Context) {
			devs := reviewCluster(t, ctx, "m4-open", seedReviewHouseholdWithSpare(t))
			a, b := devs[0], devs[1]

			a.editNote(ctx, "x00001", "a-1")
			a.sync(ctx)
			b.editNote(ctx, "x00001", "b-1")
			b.editNote(ctx, "x00002", "b-2")
			if st := b.sync(ctx); st != settings.SyncConflict {
				t.Fatalf("expected conflict on B, got %s", st)
			}
			c1, err := b.syncer.Conflict(ctx)
			b.must("conflict 1", err)
			if len(c1.CombineDrops) != 1 {
				t.Fatalf("expected 1 drop initially, got %+v", c1.CombineDrops)
			}

			// A makes a second colliding edit while B's conflict is open.
			a.editNote(ctx, "x00002", "a-2")
			a.sync(ctx)

			// Syncing B while the conflict is open must renew the stored conflict.
			if st := b.sync(ctx); st != settings.SyncConflict {
				t.Fatalf("expected conflict on B after renewal sync, got %s", st)
			}
			c2, err := b.syncer.Conflict(ctx)
			b.must("conflict 2", err)
			if len(c2.CombineDrops) != 2 {
				t.Fatalf("expected renewed conflict to show 2 drops, got %+v", c2.CombineDrops)
			}
			if c2.ID == c1.ID {
				t.Fatalf("expected renewed conflict to get a fresh ID, still %q", c1.ID)
			}
			if err := b.syncer.Resolve(ctx, c1.ID, settings.ResolveCombine); err != kernel.ErrConflict {
				t.Fatalf("Resolve with stale ID = %v, want kernel.ErrConflict", err)
			}
			if err := b.syncer.Resolve(ctx, c2.ID, settings.ResolveCombine); err != nil {
				t.Fatalf("Resolve with renewed ID: %v", err)
			}
			reviewSettleAll(ctx, a, b)
			assertReviewSame(t, a, b)
		})
	})

	t.Run("combine-tap-without-prior-sync-refuses-when-drop-list-grew", func(t *testing.T) {
		r2WithTimeout(t, 90*time.Second, func(ctx context.Context) {
			devs := reviewCluster(t, ctx, "m4-tap", seedReviewHouseholdWithSpare(t))
			a, b := devs[0], devs[1]

			a.editNote(ctx, "x00001", "a-1")
			a.sync(ctx)
			b.editNote(ctx, "x00001", "b-1")
			b.editNote(ctx, "x00002", "b-2")
			if st := b.sync(ctx); st != settings.SyncConflict {
				t.Fatalf("expected conflict on B, got %s", st)
			}
			c1, err := b.syncer.Conflict(ctx)
			b.must("conflict 1", err)
			if len(c1.CombineDrops) != 1 {
				t.Fatalf("expected 1 drop initially, got %+v", c1.CombineDrops)
			}

			// A collides on x00002; user taps Combine both immediately with c1.ID.
			a.editNote(ctx, "x00002", "a-2")
			a.sync(ctx)

			if err := b.syncer.Resolve(ctx, c1.ID, settings.ResolveCombine); err != kernel.ErrConflict {
				t.Fatalf("expected kernel.ErrConflict when drop list changed before tap, got %v", err)
			}
			c2, err := b.syncer.Conflict(ctx)
			b.must("conflict 2", err)
			if c2.ID == "" || len(c2.CombineDrops) != 2 {
				t.Fatalf("expected open renewed conflict with 2 drops after refusal, got %+v", c2)
			}
			if err := b.syncer.Resolve(ctx, c2.ID, settings.ResolveCombine); err != nil {
				t.Fatalf("Resolve with updated list: %v", err)
			}
			reviewSettleAll(ctx, a, b)
			assertReviewSame(t, a, b)
		})
	})

	t.Run("combine-tap-refuses-when-keeps-everything-now-drops-something", func(t *testing.T) {
		r2WithTimeout(t, 90*time.Second, func(ctx context.Context) {
			devs := reviewCluster(t, ctx, "m4-keepall", seedReviewHouseholdWithSpare(t))
			a, b := devs[0], devs[1]

			// A renames budget bc1 while B moves money out of bc1: they collide on bc1,
			// yet Combine both keeps both the rename and the move ("keeps everything", 0 drops).
			formA, err := a.host.Budgets.Form(ctx, "bc1", a.host.Kernel.Now())
			a.must("budget form A", err)
			formA.Draft.Name = "Renamed bc1"
			_, err = a.host.Budgets.Edit(ctx, budgets.Edit{Draft: formA.Draft, Stamp: formA.Stamp})
			a.must("rename bc1", err)
			a.sync(ctx)

			stampB, err := kernel.Query(ctx, b.host.Kernel, func(r kernel.Reader) (kernel.Stamp, error) {
				return kernel.StampOf(r, kernel.Budgets, "bc4")
			})
			b.must("stamp bc4", err)
			_, err = b.host.Budgets.Cover(ctx, budgets.Cover{
				Day:   b.host.Kernel.Now(),
				Moves: []budgets.Move{{ToID: "bc4", Stamp: stampB, From: map[string]money.Money{"bc1": money.New(300, "USD")}}},
			})
			b.must("move bc1->bc4", err)
			b.editNote(ctx, "x00002", "b-2")
			if st := b.sync(ctx); st != settings.SyncConflict {
				t.Fatalf("expected conflict on B, got %s", st)
			}
			c1, err := b.syncer.Conflict(ctx)
			b.must("conflict 1", err)
			if len(c1.CombineDrops) != 0 {
				t.Fatalf("expected 0 drops ('keeps everything') initially, got %+v", c1.CombineDrops)
			}

			// A now collides on x00002 before B taps Combine both.
			a.editNote(ctx, "x00002", "a-2")
			a.sync(ctx)

			if err := b.syncer.Resolve(ctx, c1.ID, settings.ResolveCombine); err != kernel.ErrConflict {
				t.Fatalf("expected kernel.ErrConflict when 'keeps everything' changed to dropping x00002, got %v", err)
			}
			c2, err := b.syncer.Conflict(ctx)
			b.must("conflict 2", err)
			if len(c2.CombineDrops) != 1 {
				t.Fatalf("expected 1 drop after refusal, got %+v", c2.CombineDrops)
			}
			if err := b.syncer.Resolve(ctx, c2.ID, settings.ResolveCombine); err != nil {
				t.Fatalf("Resolve with updated list: %v", err)
			}
			reviewSettleAll(ctx, a, b)
			assertReviewSame(t, a, b)
		})
	})
}

// S1: Reports after all three choices (Combine, Keep this device's, Keep the server's) and on the
// receiving device use exact command equivalence, never naming identical concurrent work or a
// command that was undone and redone on the other side as dropped.
func TestS1ExactDropReportsForAllThreeChoicesAndRedoneIdenticalCommands(t *testing.T) {
	t.Run("identical-commands-not-named-as-dropped-on-here-or-server", func(t *testing.T) {
		for _, how := range []settings.Resolution{settings.ResolveCombine, settings.ResolveHere, settings.ResolveServer} {
			t.Run(string(how), func(t *testing.T) {
				r2WithTimeout(t, 90*time.Second, func(ctx context.Context) {
					devs := reviewCluster(t, ctx, "s1-"+string(how), seedReviewHouseholdWithSpare(t))
					a, b := devs[0], devs[1]

					for _, d := range []*reviewDevice{a, b} {
						stamp, err := kernel.Query(ctx, d.host.Kernel, func(r kernel.Reader) (kernel.Stamp, error) {
							return kernel.StampOf(r, kernel.Budgets, "bc4")
						})
						d.must("stamp bc4", err)
						if _, err := d.host.Budgets.Cover(ctx, budgets.Cover{
							Day:   d.host.Kernel.Now(),
							Moves: []budgets.Move{{ToID: "bc4", Stamp: stamp, From: map[string]money.Money{"bc1": money.New(300, "USD")}}},
						}); err != nil {
							t.Fatal(err)
						}
						d.editNote(ctx, "x00003", "same")
						if _, err := d.host.Recurring.Pay(ctx, recurring.Payment{ID: "r1", Due: reviewDay(-2)}); err != nil {
							t.Fatal(err)
						}
					}
					a.editNote(ctx, "x00001", "a")
					b.editNote(ctx, "x00001", "b")
					a.sync(ctx)
					if st := b.sync(ctx); st != settings.SyncConflict {
						t.Fatalf("expected conflict on B, got %s", st)
					}
					c, err := b.syncer.Conflict(ctx)
					b.must("conflict B", err)
					if err := b.syncer.Resolve(ctx, c.ID, how); err != nil {
						t.Fatalf("resolve %s: %v", how, err)
					}
					bSt, err := b.syncer.SyncStatus(ctx)
					b.must("status B", err)
					if bSt.Settled == nil || len(bSt.Settled.Dropped) != 1 || bSt.Settled.Dropped[0].Name != "Shop 1" {
						t.Fatalf("%s settled dropped = %+v, want only Shop 1", how, bSt.Settled)
					}
					a.sync(ctx)
					aSt, err := a.syncer.SyncStatus(ctx)
					a.must("status A", err)
					if how != settings.ResolveServer {
						if len(aSt.ReplacedNames) != 1 || aSt.ReplacedNames[0].Name != "Shop 1" {
							t.Fatalf("%s receiving A ReplacedNames = %+v, want only Shop 1", how, aSt.ReplacedNames)
						}
					} else if len(aSt.ReplacedNames) != 0 {
						t.Fatalf("ResolveServer receiving A ReplacedNames = %+v, want empty", aSt.ReplacedNames)
					}
				})
			})
		}
	})

	t.Run("redone-identical-postDue-not-named-as-dropped-on-combine-or-receiver", func(t *testing.T) {
		r2WithTimeout(t, 90*time.Second, func(ctx context.Context) {
			devs := reviewCluster(t, ctx, "s1-redo", seedReviewHouseholdWithAutopost(t))
			a, b := devs[0], devs[1]

			if _, err := a.host.Recurring.PostDue(ctx); err != nil {
				t.Fatal(err)
			}
			a.editNote(ctx, "x00001", "a")
			a.sync(ctx)

			posted, err := b.host.Recurring.PostDue(ctx)
			if err != nil {
				t.Fatal(err)
			}
			undone, err := b.host.Kernel.Undo(ctx, posted.Receipt)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := b.host.Kernel.Undo(ctx, undone); err != nil {
				t.Fatal(err)
			}
			b.editNote(ctx, "x00001", "b")

			if st := b.sync(ctx); st != settings.SyncConflict {
				t.Fatalf("expected conflict on B, got %s", st)
			}
			c, err := b.syncer.Conflict(ctx)
			b.must("conflict B", err)
			if len(c.CombineDrops) != 1 || c.CombineDrops[0].Name != "Shop 1" {
				t.Fatalf("CombineDrops = %+v, want only Shop 1 (redone PostDue is not lost)", c.CombineDrops)
			}
			if err := b.combine(ctx); err != nil {
				t.Fatalf("combine B: %v", err)
			}
			bSt, err := b.syncer.SyncStatus(ctx)
			b.must("status B", err)
			if bSt.Settled == nil || len(bSt.Settled.Dropped) != 1 || bSt.Settled.Dropped[0].Name != "Shop 1" {
				t.Fatalf("Settled.Dropped = %+v, want only Shop 1", bSt.Settled)
			}
			a.sync(ctx)
			aSt, err := a.syncer.SyncStatus(ctx)
			a.must("status A", err)
			if len(aSt.ReplacedNames) != 1 || aSt.ReplacedNames[0].Name != "Shop 1" {
				t.Fatalf("receiving A ReplacedNames = %+v, want only Shop 1", aSt.ReplacedNames)
			}
		})
	})
}

// S2: Paid marks differing only by timestamp compare equal; identical automatic bill posting on
// two devices at different times (or daily vs weekly openings) settles without a conflict.
func TestS2IdenticalBillPostingAtDifferentTimesProducesNoConflict(t *testing.T) {
	t.Run("same-bills-posted-60-minutes-apart-no-conflict", func(t *testing.T) {
		r2WithTimeout(t, 90*time.Second, func(ctx context.Context) {
			var jump atomic.Int64
			// Noon, so that an hour later is the same day. For two days see TestTwoDevicesBookBillsOnTwoDays.
			clock := func() time.Time { return reviewDay(0).Add(12 * time.Hour).Add(time.Duration(jump.Load())) }
			srv := newR2ServerWay(t, false)
			aDev := bootR2Device(t, ctx, srv, "s2a-a", r2BootOpts{setPasscode: true})
			aDev.app.SetClock(clock)
			if err := aDev.app.ImportJSON(seedReviewHouseholdWithAutopost(t)); err != nil {
				t.Fatal(err)
			}
			aDev.signInAndStart(ctx, srv, "s2a", true, "")
			bDev := bootR2Device(t, ctx, srv, "s2a-b", r2BootOpts{setPasscode: true})
			bDev.app.SetClock(clock)
			bDev.signInAndStart(ctx, srv, "s2a", false, r2ServerWorkspaceID(t, ctx, aDev))
			a, b := wrapReviewDevice(t, aDev), wrapReviewDevice(t, bDev)
			reviewSettleAll(ctx, a, b)

			if _, err := a.host.Recurring.PostDue(ctx); err != nil {
				t.Fatal(err)
			}
			jump.Add(int64(60 * time.Minute))
			if _, err := b.host.Recurring.PostDue(ctx); err != nil {
				t.Fatal(err)
			}
			a.sync(ctx)
			if st := b.sync(ctx); st != settings.SyncDone {
				t.Fatalf("expected SyncDone with no conflict when both posted same bills 60 min apart, got %s", st)
			}
			a.sync(ctx)
			assertReviewSame(t, a, b)
			assertReviewPaidMarksMatchPayments(t, b.data())
			postCount := 0
			for _, e := range b.data().AuditEntries {
				if e.Command == "recurring.postDue" {
					postCount++
				}
			}
			if postCount != 1 {
				t.Fatalf("expected 1 recurring.postDue entry in Activity, got %d", postCount)
			}
		})
	})

	t.Run("daily-vs-weekly-postDue-openings-zero-conflicts", func(t *testing.T) {
		for _, away := range []int{3, 8} {
			t.Run(fmt.Sprintf("away-%d-days", away), func(t *testing.T) {
				r2WithTimeout(t, 90*time.Second, func(ctx context.Context) {
					var jump atomic.Int64
					clock := func() time.Time { return testNow().Add(time.Duration(jump.Load())) }
					srv := newR2ServerWay(t, false)
					aDev := bootR2Device(t, ctx, srv, fmt.Sprintf("s2p%d-a", away), r2BootOpts{setPasscode: true})
					aDev.app.SetClock(clock)
					if err := aDev.app.ImportJSON(seedReviewHouseholdWithAutopost(t)); err != nil {
						t.Fatal(err)
					}
					aDev.signInAndStart(ctx, srv, fmt.Sprintf("s2p%d", away), true, "")
					bDev := bootR2Device(t, ctx, srv, fmt.Sprintf("s2p%d-b", away), r2BootOpts{setPasscode: true})
					bDev.app.SetClock(clock)
					bDev.signInAndStart(ctx, srv, fmt.Sprintf("s2p%d", away), false, r2ServerWorkspaceID(t, ctx, aDev))
					a, b := wrapReviewDevice(t, aDev), wrapReviewDevice(t, bDev)
					reviewSettleAll(ctx, a, b)

					if _, err := a.host.Recurring.PostDue(ctx); err != nil {
						t.Fatal(err)
					}
					a.sync(ctx)
					if _, err := b.host.Recurring.PostDue(ctx); err != nil {
						t.Fatal(err)
					}
					if st := b.sync(ctx); st != settings.SyncDone {
						t.Fatalf("initial postDue sync = %s, want SyncDone", st)
					}
					reviewSettleAll(ctx, a, b)

					for round := range 3 {
						for range away {
							jump.Add(int64(24 * time.Hour))
							if _, err := a.host.Recurring.PostDue(ctx); err != nil {
								t.Fatal(err)
							}
							a.sync(ctx)
						}
						if _, err := b.host.Recurring.PostDue(ctx); err != nil {
							t.Fatal(err)
						}
						if st := b.sync(ctx); st != settings.SyncDone {
							t.Fatalf("round %d (away=%d): got %s, want SyncDone with 0 conflicts", round, away, st)
						}
						reviewSettleAll(ctx, a, b)
						assertReviewSame(t, a, b)
						assertReviewPaidMarksMatchPayments(t, b.data())
					}
				})
			})
		}
	})

	t.Run("same-bills-posted-60-min-apart-plus-real-diff-hides-bills-from-differs", func(t *testing.T) {
		r2WithTimeout(t, 90*time.Second, func(ctx context.Context) {
			var jump atomic.Int64
			// Noon, so that an hour later is the same day. For two days see TestTwoDevicesBookBillsOnTwoDays.
			clock := func() time.Time { return reviewDay(0).Add(12 * time.Hour).Add(time.Duration(jump.Load())) }
			srv := newR2ServerWay(t, false)
			aDev := bootR2Device(t, ctx, srv, "s2d-a", r2BootOpts{setPasscode: true})
			aDev.app.SetClock(clock)
			if err := aDev.app.ImportJSON(seedReviewHouseholdWithAutopost(t)); err != nil {
				t.Fatal(err)
			}
			aDev.signInAndStart(ctx, srv, "s2d", true, "")
			bDev := bootR2Device(t, ctx, srv, "s2d-b", r2BootOpts{setPasscode: true})
			bDev.app.SetClock(clock)
			bDev.signInAndStart(ctx, srv, "s2d", false, r2ServerWorkspaceID(t, ctx, aDev))
			a, b := wrapReviewDevice(t, aDev), wrapReviewDevice(t, bDev)
			reviewSettleAll(ctx, a, b)

			if _, err := a.host.Recurring.PostDue(ctx); err != nil {
				t.Fatal(err)
			}
			a.editNote(ctx, "x00001", "a")
			jump.Add(int64(60 * time.Minute))
			if _, err := b.host.Recurring.PostDue(ctx); err != nil {
				t.Fatal(err)
			}
			b.editNote(ctx, "x00001", "b")
			a.sync(ctx)
			if st := b.sync(ctx); st != settings.SyncConflict {
				t.Fatalf("expected conflict for x00001, got %s", st)
			}
			c, err := b.syncer.Conflict(ctx)
			b.must("conflict B", err)
			if len(c.Differences) != 1 || c.Differences[0].Name != "Shop 1" {
				t.Fatalf("Differences = %+v, want only Shop 1 (no timestamp-only bills diff)", c.Differences)
			}
		})
	})
}

// #922: Transactions carry MoneyBack. Verify that sync propagates SetMoneyBack, surfaces a
// MoneyBack-only difference in Conflict.Differences, merges it cleanly, and lets either device
// undo the SetMoneyBack entry from Activity.
func TestMoneyBackSyncConflictDiffAndUndo(t *testing.T) {
	r2WithTimeout(t, 90*time.Second, func(ctx context.Context) {
		devs := reviewCluster(t, ctx, "mb922", seedReviewHouseholdWithSpare(t))
		a, b := devs[0], devs[1]

		// Add an incoming $35 MoneyBack transaction on A (in spending category c1) and sync to B.
		amt := money.New(3500, "USD")
		_, err := a.host.Transactions.Add(ctx, transactions.Draft{
			ID: "mb-tx", AccountID: "chk", CategoryID: "c1", Payee: "Store Refund",
			Day: reviewDay(0), Amount: &amt, ComesIn: true, MoneyBack: true,
		})
		a.must("add incoming moneyBack tx", err)
		reviewSettleAll(ctx, a, b)

		detB, err := b.host.Transactions.Form(ctx, "mb-tx", transactions.Seed{})
		b.must("form B initial", err)
		if !detB.MoneyBack {
			t.Fatal("B did not receive MoneyBack=true after initial sync")
		}

		// A turns MoneyBack off, syncs to B; B sees MoneyBack=false and can undo it from Activity.
		refsA, err := a.host.Transactions.Refs(ctx, []string{"mb-tx"})
		a.must("refs A", err)
		recMB, err := a.host.Transactions.SetMoneyBack(ctx, refsA[0], false)
		a.must("unset moneyBack on A", err)
		reviewSettleAll(ctx, a, b)

		detB, err = b.host.Transactions.Form(ctx, "mb-tx", transactions.Seed{})
		b.must("form B", err)
		if detB.MoneyBack {
			t.Fatal("B did not receive MoneyBack=false after sync")
		}
		planB, err := b.host.Activity.Plan(ctx, recMB.EntryID)
		b.must("plan undo B", err)
		if _, err := b.host.Activity.Undo(ctx, recMB.EntryID, planB.Stamp); err != nil {
			t.Fatalf("B Activity.Undo(SetMoneyBack) failed: %v", err)
		}
		reviewSettleAll(ctx, a, b)
		detA, err := a.host.Transactions.Form(ctx, "mb-tx", transactions.Seed{})
		a.must("form A after undo", err)
		if !detA.MoneyBack {
			t.Fatal("A did not restore MoneyBack=true after B undid SetMoneyBack(false) in Activity")
		}

		// Conflict where A turns MoneyBack off and B edits the note (leaving MoneyBack=true).
		refsA, err = a.host.Transactions.Refs(ctx, []string{"mb-tx"})
		a.must("refs A 2", err)
		_, err = a.host.Transactions.SetMoneyBack(ctx, refsA[0], false)
		a.must("unset moneyBack A", err)

		b.editNote(ctx, "mb-tx", "kept-on-b")
		recBEdit := b.rec.list[len(b.rec.list)-1]

		a.sync(ctx)
		if st := b.sync(ctx); st != settings.SyncConflict {
			t.Fatalf("expected conflict on B for diverging MoneyBack, got %s", st)
		}
		c, err := b.syncer.Conflict(ctx)
		b.must("conflict B", err)
		foundDiff := false
		for _, d := range c.Differences {
			if d.Record == "transaction" && strings.Contains(d.Name, "Store Refund") {
				foundDiff = true
				break
			}
		}
		if !foundDiff {
			t.Fatalf("Conflict.Differences missing Store Refund for MoneyBack diff: %+v", c.Differences)
		}
		if err := b.syncer.Resolve(ctx, c.ID, settings.ResolveCombine); err != nil {
			t.Fatalf("ResolveCombine: %v", err)
		}
		reviewSettleAll(ctx, a, b)
		assertReviewSame(t, a, b)

		// B won (MoneyBack=true, Note="kept-on-b"); A can undo B's edit cleanly via Activity.
		detA, err = a.host.Transactions.Form(ctx, "mb-tx", transactions.Seed{})
		a.must("form A merged", err)
		if !detA.MoneyBack || detA.Note != "kept-on-b" {
			t.Fatalf("after Combine both: MoneyBack=%v Note=%q, want true / kept-on-b", detA.MoneyBack, detA.Note)
		}
		planA, err := a.host.Activity.Plan(ctx, recBEdit.EntryID)
		a.must("plan undo A", err)
		if _, err := a.host.Activity.Undo(ctx, recBEdit.EntryID, planA.Stamp); err != nil {
			t.Fatalf("A Activity.Undo(B's edit) failed: %v", err)
		}
		reviewSettleAll(ctx, a, b)
		assertReviewSame(t, a, b)
		detB, err = b.host.Transactions.Form(ctx, "mb-tx", transactions.Seed{})
		b.must("form B after undo", err)
		if !detB.MoneyBack || detB.Note != "" {
			t.Fatalf("after undo on A: MoneyBack=%v Note=%q, want true / empty", detB.MoneyBack, detB.Note)
		}
	})
}

func seedReviewHouseholdWithLoan(t *testing.T) []byte {
	t.Helper()
	ds, err := store.Import(seedReviewHouseholdWithSpare(t))
	if err != nil {
		t.Fatal(err)
	}
	apr := 6.0
	loan := domain.Account{
		ID: "loan", Name: "Car loan", Class: domain.ClassLiability, Type: domain.TypeLoan,
		Currency: "USD", OpeningBalance: money.New(-20_000_00, "USD"),
		InterestRateAPR: &apr, MinPayment: money.New(400_00, "USD"), TermMonths: 60,
		OriginationDate: reviewDay(400), BalanceAsOf: reviewDay(120),
	}
	ds.Accounts = append(ds.Accounts, loan)
	raw, err := store.Export(ds)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// S3: After receiving changes or combining, a month with a loan payment and no interest entry gets
// its interest booked deterministically (same ID per loan+month on all devices), while an
// intentional hand deletion of an interest entry without any payment change is not resurrected.
func TestS3LoanInterestRepairedAfterSyncAndCombine(t *testing.T) {
	payLoan := func(ctx context.Context, d *reviewDevice, id string) kernel.Receipt {
		r, err := d.host.Accounts.Transfer(ctx, accounts.Transfer{
			ID: id, FromAccountID: "chk", ToAccountID: "loan",
			Amount: money.New(400_00, "USD"), Description: "loan", Day: reviewDay(40),
		})
		d.must("loan transfer "+id, err)
		return r.Receipt
	}
	wantID := "loan-interest-loan-" + reviewDay(40).UTC().Format("2006-01")
	findInterest := func(ds store.Dataset) (domain.Transaction, bool) {
		for _, tx := range ds.Transactions {
			if tx.ID == wantID {
				return tx, true
			}
		}
		return domain.Transaction{}, false
	}

	for _, bFirst := range []bool{false, true} {
		name := "undo-here-another-payment-there-a-first"
		if bFirst {
			name = "undo-here-another-payment-there-b-first"
		}
		t.Run(name, func(t *testing.T) {
			r2WithTimeout(t, 90*time.Second, func(ctx context.Context) {
				devs := reviewCluster(t, ctx, fmt.Sprintf("s3-undo-%v", bFirst), seedReviewHouseholdWithLoan(t))
				a, b := devs[0], devs[1]

				rec1 := payLoan(ctx, a, "l1")
				reviewSettleAll(ctx, a, b)
				origInt, ok := findInterest(a.data())
				if !ok {
					t.Fatalf("expected initial interest %s after l1", wantID)
				}

				// A undoes l1 (removing l1 + interest); offline B adds l2 in the same month.
				if _, err := a.host.Kernel.Undo(ctx, rec1); err != nil {
					t.Fatalf("undo l1: %v", err)
				}
				payLoan(ctx, b, "l2")

				if bFirst {
					b.sync(ctx)
					a.sync(ctx)
				} else {
					a.sync(ctx)
					b.sync(ctx)
				}
				reviewSettleAll(ctx, a, b)
				assertReviewSame(t, a, b)

				gotA, okA := findInterest(a.data())
				gotB, okB := findInterest(b.data())
				if !okA || !okB {
					t.Fatalf("missing loan interest %s after sync: onA=%v onB=%v", wantID, okA, okB)
				}
				a.assertHistoryMatchesRecords(ctx, a, b)
				b.assertHistoryMatchesRecords(ctx, a, b)
				if gotA.Amount != origInt.Amount || gotB.Amount != origInt.Amount {
					t.Fatalf("repaired interest amount = A:%v B:%v, want %v", gotA.Amount, gotB.Amount, origInt.Amount)
				}
			})
		})
	}

	t.Run("both-pay-in-same-month-offline-combine-keeps-interest", func(t *testing.T) {
		r2WithTimeout(t, 90*time.Second, func(ctx context.Context) {
			devs := reviewCluster(t, ctx, "s3-both", seedReviewHouseholdWithLoan(t))
			a, b := devs[0], devs[1]

			payLoan(ctx, a, "l1")
			payLoan(ctx, b, "l2")
			a.sync(ctx)
			if st := b.sync(ctx); st == settings.SyncConflict {
				c, err := b.syncer.Conflict(ctx)
				b.must("conflict B", err)
				if err := b.syncer.Resolve(ctx, c.ID, settings.ResolveCombine); err != nil {
					t.Fatalf("ResolveCombine: %v", err)
				}
			}
			reviewSettleAll(ctx, a, b)
			assertReviewSame(t, a, b)
			if _, ok := findInterest(a.data()); !ok {
				t.Fatalf("missing loan interest %s after combine", wantID)
			}
		})
	})

	t.Run("combine-books-the-interest-at-once", func(t *testing.T) {
		r2WithTimeout(t, 90*time.Second, func(ctx context.Context) {
			devs := reviewCluster(t, ctx, "s3-combine", seedReviewHouseholdWithLoan(t))
			a, b := devs[0], devs[1]
			first := payLoan(ctx, a, "l1")
			reviewSettleAll(ctx, a, b)

			// A takes its payment back together with the interest. B, offline, adds another one in the
			// same month, and both change one note, which asks a question.
			_, err := a.host.Kernel.Undo(ctx, first)
			a.must("undo l1", err)
			a.editNote(ctx, "x00001", "a")
			a.sync(ctx)
			payLoan(ctx, b, "l2")
			b.editNote(ctx, "x00001", "b")
			if st := b.sync(ctx); st != settings.SyncConflict {
				t.Fatalf("expected a conflict on B, got %s", st)
			}
			b.must("combine", b.combine(ctx))
			if _, ok := findInterest(b.data()); !ok {
				t.Errorf("no interest %s right after Combine both", wantID)
			}
			reviewSettleAll(ctx, a, b)
			assertReviewSame(t, a, b)
			if _, ok := findInterest(a.data()); !ok {
				t.Errorf("no interest %s on the other device", wantID)
			}
		})
	})

	t.Run("hand-deleted-interest-without-payment-change-stays-deleted", func(t *testing.T) {
		r2WithTimeout(t, 90*time.Second, func(ctx context.Context) {
			devs := reviewCluster(t, ctx, "s3-del", seedReviewHouseholdWithLoan(t))
			a, b := devs[0], devs[1]

			payLoan(ctx, a, "l1")
			reviewSettleAll(ctx, a, b)
			refs, err := a.host.Transactions.Refs(ctx, []string{wantID})
			a.must("refs interest", err)
			if _, err := a.host.Transactions.Remove(ctx, refs); err != nil {
				t.Fatalf("delete interest: %v", err)
			}
			reviewSettleAll(ctx, a, b)
			assertReviewSame(t, a, b)
			if _, ok := findInterest(b.data()); ok {
				t.Fatalf("intentionally deleted interest %s was resurrected on B", wantID)
			}
		})
	})
}

func seedReviewHouseholdWithMergeableCats(t *testing.T) []byte {
	t.Helper()
	ds, err := store.Import(seedReviewHouseholdWithSpare(t))
	if err != nil {
		t.Fatal(err)
	}
	ds.Categories = append(ds.Categories,
		domain.Category{ID: "m1", Name: "Merged One", Kind: domain.KindExpense},
		domain.Category{ID: "m2", Name: "Removed Two", Kind: domain.KindExpense},
	)
	ds.Transactions[40].CategoryID = "m1"
	raw, err := store.Export(ds)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// S4: After receiving changes or combining, a payment, split line, budget, rule, bill or template
// pointing to a gone category moves along to the merge target when the category was merged, and
// otherwise becomes "no category", named identically in Activity on all devices.
func TestS4GoneCategoryRepairedAfterSyncAndCombine(t *testing.T) {
	t.Run("category-merged-moves-all-six-ref-kinds-along", func(t *testing.T) {
		r2WithTimeout(t, 90*time.Second, func(ctx context.Context) {
			devs := reviewCluster(t, ctx, "s4-merge", seedReviewHouseholdWithMergeableCats(t))
			a, b := devs[0], devs[1]

			// A merges m1 into c2.
			stamp, err := kernel.Query(ctx, a.host.Kernel, func(r kernel.Reader) (kernel.Stamp, error) {
				return kernel.StampOf(r, kernel.Categories, "m1")
			})
			a.must("stamp m1", err)
			_, err = a.host.Categories.Merge(ctx, categories.Merge{
				FromID: "m1", Stamp: stamp, Into: categories.MergeTarget{ID: "c2"},
			})
			a.must("merge m1->c2", err)

			// Offline, B uses m1 in a payment, split line, budget, rule, bill, and template.
			amt := money.New(555, "USD")
			_, err = b.host.Transactions.Add(ctx, transactions.Draft{
				ID: "pcat", AccountID: "chk", CategoryID: "m1", Payee: "New pcat",
				Day: reviewDay(0), Amount: &amt,
			})
			b.must("add pcat", err)

			sf, err := b.host.Transactions.SplitForm(ctx, "x00002")
			b.must("split form", err)
			part := sf.Amount.Amount / 2
			_, err = b.host.Transactions.Split(ctx, transactions.Split{
				Ref: sf.Ref,
				Lines: []transactions.SplitLine{
					{ID: "sl1", CategoryID: "m1", Amount: &money.Money{Amount: part, Currency: "USD"}},
					{ID: "sl2", CategoryID: "c2"},
				},
			})
			b.must("split x00002", err)

			_, err = b.host.Kernel.Do(ctx, kernel.Command{Name: "budgets.add", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				return kernel.Create(tx, kernel.Budgets, domain.Budget{
					ID: "bm1", Name: "M1 Budget", CategoryID: "m1", Period: domain.PeriodMonthly,
					Limit: money.New(100_00, "USD"),
				})
			}})
			b.must("add budget bm1", err)

			_, err = b.host.Kernel.Do(ctx, kernel.Command{Name: "rules.add", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				return kernel.Create(tx, kernel.Rules, rules.Rule{ID: "rm1", Match: "bakery", SetCategoryID: "m1", Order: 1})
			}})
			b.must("add rule rm1", err)

			_, err = b.host.Recurring.Add(ctx, recurring.Draft{
				ID: "billm1", Name: "Club", AccountID: "chk", CategoryID: "m1",
				Amount: money.New(15_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: reviewDay(-10),
			})
			b.must("add bill billm1", err)

			b.setValue(ctx, kernel.Values, txntemplate.Key, `{"items":[{"id":"tm1","name":"Coffee Run","categoryId":"m1"}]}`)

			a.sync(ctx)
			b.sync(ctx)
			reviewSettleAll(ctx, a, b)
			assertReviewSame(t, a, b)

			ds := b.data()
			for _, tx := range ds.Transactions {
				if tx.ID == "pcat" && tx.CategoryID != "c2" {
					t.Errorf("pcat.CategoryID = %q, want c2", tx.CategoryID)
				}
				if tx.ID == "x00002" {
					for _, sp := range tx.Splits {
						if sp.CategoryID == "m1" {
							t.Errorf("x00002 split still points to gone m1: %+v", tx.Splits)
						}
					}
					if len(tx.Splits) == 0 || tx.Splits[0].CategoryID != "c2" {
						t.Errorf("x00002 split[0].CategoryID = %+v, want c2", tx.Splits)
					}
				}
			}
			for _, bud := range ds.Budgets {
				if bud.ID == "bm1" && bud.CategoryID != "c2" {
					t.Errorf("budget bm1.CategoryID = %q, want c2", bud.CategoryID)
				}
			}
			for _, rl := range ds.Rules {
				if rl.ID == "rm1" && rl.SetCategoryID != "c2" {
					t.Errorf("rule rm1.SetCategoryID = %q, want c2", rl.SetCategoryID)
				}
			}
			for _, rec := range ds.Recurring {
				if rec.ID == "billm1" && rec.CategoryID != "c2" {
					t.Errorf("bill billm1.CategoryID = %q, want c2", rec.CategoryID)
				}
			}
			var tmpls txntemplate.Store
			if err := json.Unmarshal([]byte(ds.KV[txntemplate.Key]), &tmpls); err != nil || len(tmpls.Items) != 1 || tmpls.Items[0].CategoryID != "c2" {
				t.Errorf("template tm1 = %s, want categoryId c2", ds.KV[txntemplate.Key])
			}
			// Activity has one entry for each of the six repaired records, on both devices, and the
			// records are what Activity says.
			repaired := map[string]string{}
			for _, e := range ds.AuditEntries {
				if e.Command == "sync.repair" {
					if len(e.Changes) != 1 {
						t.Fatalf("a repair of %d records: %+v", len(e.Changes), e)
					}
					repaired[e.Changes[0].Table+"/"+e.Changes[0].ID] = e.Changes[0].Name
				}
			}
			want := map[string]string{"transactions/pcat": "New pcat", "transactions/x00002": "Shop 2", "budgets/bm1": "M1 Budget",
				"rules/rm1": "bakery", "recurring/billm1": "Club", "appkv/" + txntemplate.Key: ""}
			if !maps.Equal(repaired, want) {
				t.Errorf("repairs in Activity = %v, want %v", repaired, want)
			}
			b.assertHistoryMatchesRecords(ctx, a, b)

			// Undoing the payment that B added takes its repair along.
			i := slices.IndexFunc(b.rec.list, func(r kernel.Receipt) bool { return r.Command == "transactions.add" })
			added := b.rec.list[i].EntryID
			plan, err := b.host.Activity.Plan(ctx, added)
			b.must("plan the undo of the payment", err)
			_, err = b.host.Activity.Undo(ctx, added, plan.Stamp)
			b.must("undo the payment", err)
			if reviewHasTx(b.data(), "pcat") {
				t.Error("the payment is still there after its undo")
			}
		})
	})

	t.Run("category-removed-clears-payment-and-split-to-no-category", func(t *testing.T) {
		r2WithTimeout(t, 90*time.Second, func(ctx context.Context) {
			devs := reviewCluster(t, ctx, "s4-rem", seedReviewHouseholdWithMergeableCats(t))
			a, b := devs[0], devs[1]

			// A removes unused category m2.
			_, err := a.host.Categories.RemoveUnused(ctx, []string{"m2"})
			a.must("remove m2", err)

			// Offline, B files a payment and a split in m2.
			amt := money.New(444, "USD")
			_, err = b.host.Transactions.Add(ctx, transactions.Draft{
				ID: "prem", AccountID: "chk", CategoryID: "m2", Payee: "Gone Cat Shop",
				Day: reviewDay(0), Amount: &amt,
			})
			b.must("add prem", err)

			a.sync(ctx)
			b.sync(ctx)
			reviewSettleAll(ctx, a, b)
			assertReviewSame(t, a, b)

			ds := b.data()
			for _, tx := range ds.Transactions {
				if tx.ID == "prem" && tx.CategoryID != "" {
					t.Errorf("prem.CategoryID = %q, want empty (no category)", tx.CategoryID)
				}
			}
		})
	})
}

// S5: Dropped CSV imports and auto-posted bills carry their real file / bill names instead of
// generic "bulk" descriptions.
func TestS5DroppedImportAndPostedBillsCarryRealNames(t *testing.T) {
	r2WithTimeout(t, 90*time.Second, func(ctx context.Context) {
		devs := reviewCluster(t, ctx, "s5names", seedReviewHouseholdWithAutopost(t))
		a, b := devs[0], devs[1]

		// A imports bank.csv and edits x00001; B posts 3 due bills and edits x00001.
		importReviewCSV(t, ctx, a, "bank", "bank", 8)
		a.editNote(ctx, "x00001", "a")
		a.sync(ctx)

		_, err := b.host.Recurring.PostDue(ctx)
		b.must("postDue B", err)
		b.editNote(ctx, "x00001", "b")
		if st := b.sync(ctx); st != settings.SyncConflict {
			t.Fatalf("expected conflict on B, got %s", st)
		}
		c, err := b.syncer.Conflict(ctx)
		b.must("conflict B", err)
		if err := b.syncer.Resolve(ctx, c.ID, settings.ResolveHere); err != nil {
			t.Fatalf("ResolveHere: %v", err)
		}
		stB, err := b.syncer.SyncStatus(ctx)
		b.must("status B", err)
		foundImport, payments := false, 0
		if stB.Settled != nil {
			for _, d := range stB.Settled.Dropped {
				if d.Kind == "imported" && d.Name == "bank.csv" {
					foundImport = true
				}
				if d.Kind == "payment" && strings.HasPrefix(d.Name, "SHOP bank ") && d.Amount.IsNegative() && !d.Day.IsZero() {
					payments++
				}
			}
		}
		if payments != 8 {
			t.Errorf("%d of the 8 payments of the dropped import are named: %+v", payments, stB.Settled)
		}
		if !foundImport {
			t.Errorf("Settled.Dropped after dropping import = %+v, want {Kind:imported Name:bank.csv}", stB.Settled)
		}

		// Now test ResolveServer dropping B's posted bills on a second cluster.
		devs2 := reviewCluster(t, ctx, "s5bills", seedReviewHouseholdWithAutopost(t))
		a2, b2 := devs2[0], devs2[1]
		a2.editNote(ctx, "x00001", "a2")
		a2.sync(ctx)
		_, err = b2.host.Recurring.PostDue(ctx)
		b2.must("postDue B2", err)
		b2.editNote(ctx, "x00001", "b2")
		if st := b2.sync(ctx); st != settings.SyncConflict {
			t.Fatalf("expected conflict on B2, got %s", st)
		}
		c2, err := b2.syncer.Conflict(ctx)
		b2.must("conflict B2", err)
		if err := b2.syncer.Resolve(ctx, c2.ID, settings.ResolveServer); err != nil {
			t.Fatalf("ResolveServer: %v", err)
		}
		stB2, err := b2.syncer.SyncStatus(ctx)
		b2.must("status B2", err)
		foundPosted := false
		if stB2.Settled != nil {
			for _, d := range stB2.Settled.Dropped {
				if d.Kind == "posted-bills" && d.Name != "" && d.Count == 3 {
					foundPosted = true
				}
			}
		}
		if !foundPosted {
			t.Errorf("Settled.Dropped after dropping PostDue = %+v, want {Kind:posted-bills Name:... Count:3}", stB2.Settled)
		}
	})
}

// A move of budget money that another device's choice took away goes away with both of its budgets, also
// when the other device renamed one of them. It used to come back for the renamed budget alone, and money
// was gone from the plan.
func TestARenamedBudgetDoesNotBringBackHalfOfADroppedMove(t *testing.T) {
	r2WithTimeout(t, 60*time.Second, func(ctx context.Context) {
		devs := reviewCluster(t, ctx, "halfmove", seedReviewHousehold(t, 60, 0))
		a, b := devs[0], devs[1]
		b.cover(ctx, "bc1", "bc3", 111)
		if st := b.sync(ctx); st != settings.SyncDone {
			t.Fatalf("B sends its move: %s", st)
		}
		form, err := a.host.Budgets.Form(ctx, "bc1", a.host.Kernel.Now())
		a.must("form", err)
		form.Name = "Transit"
		_, err = a.host.Budgets.Edit(ctx, budgets.Edit{Draft: form.Draft, Stamp: form.Stamp})
		a.must("rename", err)
		a.editNote(ctx, "x00001", "from A")
		if st := a.sync(ctx); st == settings.SyncConflict {
			c, err := a.syncer.Conflict(ctx)
			a.must("conflict", err)
			a.must("keep what A has", a.syncer.Resolve(ctx, c.ID, settings.ResolveHere))
		} else {
			t.Fatalf("A renames what B moved money out of: %s, want a conflict", st)
		}
		b.editNote(ctx, "x00001", "from B")
		if st := b.sync(ctx); st != settings.SyncConflict {
			t.Fatalf("B changed the payment that A changed: %s, want a conflict", st)
		}
		b.must("combine", b.combine(ctx))
		for _, d := range devs {
			d.sync(ctx)
		}
		assertReviewSame(t, devs...)
		if sum := reviewBudgetSum(b.data()); sum != 400000 {
			t.Errorf("the plan has %d cents, want 400000", sum)
		}
		if i := slices.IndexFunc(b.data().Budgets, func(x domain.Budget) bool { return x.ID == "bc1" }); b.data().Budgets[i].Name != "Transit" {
			t.Errorf("the budget is called %q, want the new name", b.data().Budgets[i].Name)
		}
	})
}

// The phone paid a bill and undid it while a conflict was open, so both steps wait on their own. The
// paid list ends as it began. The laptop posted its bills in between, and they keep their paid marks.
func TestAPaymentThatWasUndoneDoesNotHideTheMarksOfTheOtherDevice(t *testing.T) {
	r2WithTimeout(t, 60*time.Second, func(ctx context.Context) {
		devs := reviewCluster(t, ctx, "undonepay", seedReviewHouseholdWithAutopost(t))
		laptop, phone := devs[0], devs[1]
		_, err := laptop.host.Recurring.PostDue(ctx)
		laptop.must("post", err)
		laptop.editNote(ctx, "x00001", "a note")
		if st := laptop.sync(ctx); st != settings.SyncDone {
			t.Fatalf("the laptop: %s", st)
		}
		receipt, err := phone.host.Recurring.Pay(ctx, recurring.Payment{ID: "r3", Due: reviewDay(-4)})
		phone.must("pay", err)
		phone.editNote(ctx, "x00001", "another note")
		if st := phone.sync(ctx); st != settings.SyncConflict {
			t.Fatalf("the phone: %s, want a conflict", st)
		}
		_, err = phone.host.Kernel.Undo(ctx, receipt.Receipt)
		phone.must("undo", err)
		if st := phone.sync(ctx); st != settings.SyncConflict {
			t.Fatalf("the phone after the undo: %s, want a conflict", st)
		}
		phone.must("combine", phone.combine(ctx))
		for _, d := range devs {
			d.sync(ctx)
		}
		assertReviewSame(t, devs...)
		if n := len(phone.data().Transactions); n <= 60 {
			t.Fatalf("the posted bills are gone: %d payments", n)
		}
		assertReviewPaymentsAreMarked(t, phone.data())
		assertReviewPaidMarksMatchPayments(t, phone.data())
	})
}

// One device pays a bill and undoes that, in two steps that are sent on their own. The other device pays
// another bill meanwhile. The mark of that one stays, whichever of the two syncs last.
func TestAMarkThatWasPutBackDoesNotTakeTheOtherDevicesMarkWithIt(t *testing.T) {
	for _, last := range []string{"the one that paid", "the one that undid"} {
		t.Run(last, func(t *testing.T) {
			r2WithTimeout(t, 60*time.Second, func(ctx context.Context) {
				devs := reviewCluster(t, ctx, "putback"+strings.ReplaceAll(last[8:], " ", ""), seedReviewHousehold(t, 60, 5))
				paid, undid := devs[0], devs[1]
				if last == "the one that undid" { // its two steps wait on their own because it is offline
					undid.caller.setHook(func(context.Context, string) error { return errors.New("offline") })
				}
				receipt, err := undid.host.Recurring.Pay(ctx, recurring.Payment{ID: "r3", Due: reviewDay(-4)})
				undid.must("pay", err)
				undid.sync(ctx)
				_, err = undid.host.Kernel.Undo(ctx, receipt.Receipt)
				undid.must("undo", err)
				undid.sync(ctx)
				_, err = paid.host.Recurring.Pay(ctx, recurring.Payment{ID: "r2", Due: reviewDay(-3)})
				paid.must("pay the other bill", err)
				undid.caller.setHook(nil)
				for range 2 {
					for _, d := range devs {
						if st := d.sync(ctx); st != settings.SyncDone {
							t.Fatalf("%s: %s", d.devID, st)
						}
					}
				}
				assertReviewSame(t, devs...)
				for _, d := range devs {
					if want := "recurring:r2|" + reviewDay(-3).Format("2006-01-02"); !strings.Contains(d.data().KV[bills.PaidKey], want) {
						t.Errorf("%s: the paid marks are %s, without %s", d.devID, d.data().KV[bills.PaidKey], want)
					}
				}
			})
		})
	}
}

// What another device sent can have a later time than now, because its clock is ahead. Whoever changes
// the same record then can still take that back, put it back again, and both devices agree.
func TestAChangeCanBeUndoneAfterASyncFromADeviceWhoseClockIsAhead(t *testing.T) {
	r2WithTimeout(t, 60*time.Second, func(ctx context.Context) {
		devs := reviewCluster(t, ctx, "clock-ahead", seedReviewHouseholdWithSpare(t))
		here, ahead := devs[0], devs[1]
		ahead.app.SetClock(func() time.Time { return testNow().Add(3 * time.Hour) })
		ahead.editNote(ctx, "x00001", "theirs")
		reviewSettleAll(ctx, ahead, here)

		note := func(want string) {
			t.Helper()
			reviewSettleAll(ctx, here, ahead)
			assertReviewSame(t, here, ahead)
			f, err := here.host.Transactions.Form(ctx, "x00001", transactions.Seed{})
			here.must("form", err)
			if f.Note != want {
				t.Errorf("the note is %q, want %q", f.Note, want)
			}
		}
		f, err := here.host.Transactions.Form(ctx, "x00001", transactions.Seed{})
		here.must("form", err)
		f.Note = "mine"
		edited, err := here.host.Transactions.Edit(ctx, f.Edit)
		here.must("edit", err)
		note("mine")
		undone, err := here.host.Kernel.Undo(ctx, edited)
		here.must("undo", err)
		note("theirs")
		_, err = here.host.Kernel.Undo(ctx, undone)
		here.must("put it back", err)
		note("mine")
	})
}
