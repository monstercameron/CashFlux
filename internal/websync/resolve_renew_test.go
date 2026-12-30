// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/store"
)

// R7-specialist-10-1: after a conflict, later saves on either device must not block "Combine both"
// forever; Resolve renews from live local data + unsent changes + newest server copy, reports a
// remaining conflict with kernel.ErrConflict instead of succeeding silently, and never pushes out
// earlier safety copies on repeated or refused tries.
func TestCombineBothRenewsAfterLaterChangesAndReportsRemainingConflict(t *testing.T) {
	setup := func(t *testing.T, ctx context.Context, user string) (*r2Device, *r2Device, *apphost.Host, *apphost.Host) {
		t.Helper()
		srv := newR2ServerWay(t, false)
		a := bootR2Device(t, ctx, srv, user+"-a", r2BootOpts{setPasscode: true})
		if err := a.app.PutAccount(edgeAccount("acc", "Main", 10000)); err != nil {
			t.Fatal(err)
		}
		a.signInAndStart(ctx, srv, user, true, "")
		b := bootR2Device(t, ctx, srv, user+"-b", r2BootOpts{setPasscode: true})
		b.signInAndStart(ctx, srv, user, false, r2ServerWorkspaceID(t, ctx, a))

		ha, err := apphost.New(a.app, apphost.Options{Observers: []kernel.Observer{a.keeper, a.syncer}})
		if err != nil {
			t.Fatal(err)
		}
		hb, err := apphost.New(b.app, apphost.Options{Observers: []kernel.Observer{b.keeper, b.syncer}})
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range []*r2Device{a, b} {
			if err := d.syncer.SyncNow(ctx); err != nil {
				t.Fatal(err)
			}
		}

		// Create an initial real conflict on acc.
		if err := a.app.PutAccount(edgeAccount("acc", "Main A", 11000)); err != nil {
			t.Fatal(err)
		}
		a.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.edit"})
		if err := b.app.PutAccount(edgeAccount("acc", "Main B", 12000)); err != nil {
			t.Fatal(err)
		}
		b.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.edit"})
		for _, d := range []*r2Device{a, b} {
			if err := d.keeper.Save(ctx); err != nil {
				t.Fatal(err)
			}
			_ = d.syncer.SyncNow(ctx)
		}
		if st, _ := b.syncer.SyncStatus(ctx); st.State != settings.SyncConflict {
			t.Fatalf("expected initial conflict on B, got %q", st.State)
		}

		// Later changes on BOTH devices while B is in conflict.
		if _, err := hb.Dashboard.Visit(ctx); err != nil {
			t.Fatal(err)
		}
		if err := a.app.PutAccount(edgeAccount("na", "New on A", 100)); err != nil {
			t.Fatal(err)
		}
		a.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
		if err := b.app.PutAccount(edgeAccount("nb", "New on B", 200)); err != nil {
			t.Fatal(err)
		}
		b.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
		for _, d := range []*r2Device{a, b} {
			if err := d.keeper.Save(ctx); err != nil {
				t.Fatal(err)
			}
			_ = d.syncer.SyncNow(ctx)
		}
		return a, b, ha, hb
	}

	accountNames := func(d *r2Device) []string {
		var names []string
		for _, a := range d.app.Accounts() {
			names = append(names, a.Name)
		}
		slices.Sort(names)
		return names
	}

	t.Run("combine both renews live data and keeps New on A and New on B on both devices", func(t *testing.T) {
		r2WithTimeout(t, 40*time.Second, func(ctx context.Context) {
			a, b, _, _ := setup(t, ctx, "rncomb")
			c, err := b.syncer.Conflict(ctx)
			if err != nil || c.ID == "" {
				t.Fatalf("Conflict: (%+v, %v)", c, err)
			}
			if err := b.syncer.Resolve(ctx, c.ID, settings.ResolveCombine); err != nil {
				t.Fatalf("Resolve(ResolveCombine) after later edits failed: %v", err)
			}
			for _, d := range []*r2Device{a, b, a, b} {
				if err := d.keeper.Save(ctx); err != nil {
					t.Fatal(err)
				}
				if err := d.syncer.SyncNow(ctx); err != nil {
					t.Fatalf("%s SyncNow: %v", d.devID, err)
				}
				st, err := d.syncer.SyncStatus(ctx)
				if err != nil {
					t.Fatal(err)
				}
				if st.State != settings.SyncDone {
					t.Fatalf("%s want SyncDone, got %q", d.devID, st.State)
				}
			}
			want := []string{"Main B", "New on A", "New on B"}
			for _, d := range []*r2Device{a, b} {
				if got := accountNames(d); !slices.Equal(got, want) {
					t.Errorf("%s accounts = %v, want %v", d.devID, got, want)
				}
			}
		})
	})

	t.Run("keep this device overtaken by server reports ErrConflict and does not claim settled", func(t *testing.T) {
		r2WithTimeout(t, 40*time.Second, func(ctx context.Context) {
			a, b, _, _ := setup(t, ctx, "rnhere")
			c1, err := b.syncer.Conflict(ctx)
			if err != nil || c1.ID == "" {
				t.Fatalf("Conflict: (%+v, %v)", c1, err)
			}
			// A pushes another change after B read c1 so B's ResolveHere is overtaken on the server.
			if err := a.app.PutAccount(edgeAccount("na2", "Newer on A", 150)); err != nil {
				t.Fatal(err)
			}
			a.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			if err := a.keeper.Save(ctx); err != nil {
				t.Fatal(err)
			}
			if err := a.syncer.SyncNow(ctx); err != nil {
				t.Fatal(err)
			}
			// First try is overtaken by Newer on A on the server: Resolve must report ErrConflict, not nil.
			err = b.syncer.Resolve(ctx, c1.ID, settings.ResolveHere)
			if !errors.Is(err, kernel.ErrConflict) {
				t.Fatalf("first Resolve(ResolveHere) while server moved ahead = %v, want kernel.ErrConflict", err)
			}
			st, err := b.syncer.SyncStatus(ctx)
			if err != nil || st.State != settings.SyncConflict {
				t.Fatalf("status after overtaken ResolveHere = (%+v, %v), want SyncConflict", st, err)
			}
			c2, err := b.syncer.Conflict(ctx)
			if err != nil || c2.ID == "" || c2.ID == c1.ID {
				t.Fatalf("expected refreshed conflict after ErrConflict, got c1=%q c2=%+v err=%v", c1.ID, c2, err)
			}
			// Second try with the updated conflict ID succeeds and settles cleanly.
			if err := b.syncer.Resolve(ctx, c2.ID, settings.ResolveHere); err != nil {
				t.Fatalf("second Resolve(ResolveHere): %v", err)
			}
			for _, d := range []*r2Device{a, b} {
				if err := d.syncer.SyncNow(ctx); err != nil {
					t.Fatal(err)
				}
			}
			if st, _ := b.syncer.SyncStatus(ctx); st.State != settings.SyncDone {
				t.Fatalf("B after second try = %q, want SyncDone", st.State)
			}
		})
	})

	t.Run("keep the servers saves a safety copy of live local data before replacing", func(t *testing.T) {
		r2WithTimeout(t, 40*time.Second, func(ctx context.Context) {
			a, b, _, _ := setup(t, ctx, "rnsrv")
			c, err := b.syncer.Conflict(ctx)
			if err != nil || c.ID == "" {
				t.Fatalf("Conflict: (%+v, %v)", c, err)
			}
			if err := b.syncer.Resolve(ctx, c.ID, settings.ResolveServer); err != nil {
				t.Fatalf("Resolve(ResolveServer): %v", err)
			}
			// Safety copy of B must exist and contain "New on B".
			safety, err := b.dev.Safety(ctx)
			if err != nil {
				t.Fatal(err)
			}
			var foundNewOnB bool
			for _, cp := range safety.Copies {
				if cp.Why != settings.CopyConflict {
					continue
				}
				f, err := b.dev.CopyFile(ctx, cp.ID)
				if err != nil {
					t.Fatal(err)
				}
				ds, err := store.Import(f.Data)
				if err != nil {
					t.Fatal(err)
				}
				for _, acc := range ds.Accounts {
					if acc.Name == "New on B" {
						foundNewOnB = true
					}
				}
			}
			if !foundNewOnB {
				t.Fatal("safety copy before ResolveServer did not preserve New on B")
			}
			for _, d := range []*r2Device{a, b} {
				if err := d.syncer.SyncNow(ctx); err != nil {
					t.Fatal(err)
				}
			}
			want := []string{"Main A", "New on A"}
			if got := accountNames(b); !slices.Equal(got, want) {
				t.Errorf("B accounts after ResolveServer = %v, want %v", got, want)
			}
		})
	})
}

func TestRepeatedConflictCopiesNeverPushOutEarlierDailyCopy(t *testing.T) {
	r2WithTimeout(t, 40*time.Second, func(ctx context.Context) {
		srv := newR2ServerWay(t, false)
		a := bootR2Device(t, ctx, srv, "cp-a", r2BootOpts{setPasscode: true})
		if err := a.app.PutAccount(edgeAccount("acc", "Main", 10000)); err != nil {
			t.Fatal(err)
		}
		localJSON, err := a.app.ExportJSON()
		if err != nil {
			t.Fatal(err)
		}
		if err := a.dev.KeepDailySyncCopy(ctx, localJSON); err != nil {
			t.Fatal(err)
		}
		was, err := a.dev.Safety(ctx)
		if err != nil || len(was.Copies) != 1 {
			t.Fatalf("initial safety copies = (%+v, %v), want 1", was.Copies, err)
		}
		dailyID := was.Copies[0].ID

		for try := 1; try <= 4; try++ {
			if err := a.dev.KeepSyncCopies(ctx, localJSON, localJSON); err != nil {
				t.Fatalf("try %d KeepSyncCopies: %v", try, err)
			}
			safety, err := a.dev.Safety(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if len(safety.Copies) != 3 {
				t.Fatalf("try %d copies count = %d, want 3 (daily + conflict + server)", try, len(safety.Copies))
			}
			var dailyThere bool
			for _, cp := range safety.Copies {
				if cp.ID == dailyID {
					dailyThere = true
				}
			}
			if !dailyThere {
				t.Fatalf("try %d pushed out earlier daily safety copy %s", try, dailyID)
			}
		}
	})
}
