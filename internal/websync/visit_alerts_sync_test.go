// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/copytext"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Opening Home or checking alerts on two devices without editing household data must not raise a conflict (R7-specialist-10-2).
func TestOpeningOnTwoDevicesDoesNotConflict(t *testing.T) {
	for _, tc := range []struct {
		name         string
		visit, check bool
	}{
		{"home", true, false},
		{"alerts", false, true},
		{"both", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r2WithTimeout(t, 40*time.Second, func(ctx context.Context) {
				srv := newR2ServerWay(t, false)
				a := bootR2Device(t, ctx, srv, "open-a", r2BootOpts{setPasscode: true})
				if err := a.app.PutAccount(edgeAccount("acc", "Main", 10000)); err != nil {
					t.Fatal(err)
				}
				bill := domain.Recurring{
					ID: "rent", Label: "Rent", AccountID: "acc",
					Amount: money.New(-90000, "USD"), Cadence: domain.CadenceMonthly,
					NextDue: testNow().AddDate(0, 0, 1),
				}
				if err := a.app.PutRecurring(bill); err != nil {
					t.Fatal(err)
				}
				a.signInAndStart(ctx, srv, "open"+tc.name, true, "")
				// Visits and alerts are stamped in whole seconds, and the second device opens the app later.
				later := func() time.Time { return testNow().Add(2 * time.Second) }
				b := bootR2Device(t, ctx, srv, "open-b", r2BootOpts{setPasscode: true, now: later})
				b.signInAndStart(ctx, srv, "open"+tc.name, false, r2ServerWorkspaceID(t, ctx, a))

				syncAndExpectDone := func(when string, d *r2Device) {
					t.Helper()
					if err := d.syncer.SyncNow(ctx); err != nil {
						t.Fatalf("%s (%s): SyncNow: %v", when, d.devID, err)
					}
					st, err := d.syncer.SyncStatus(ctx)
					if err != nil {
						t.Fatalf("%s (%s): SyncStatus: %v", when, d.devID, err)
					}
					if st.State != settings.SyncDone || st.Waiting != 0 {
						t.Fatalf("%s (%s): want state=done waiting=0, got state=%q waiting=%d", when, d.devID, st.State, st.Waiting)
					}
				}
				syncAndExpectDone("start", a)
				syncAndExpectDone("start", b)

				open := func(d *r2Device) {
					host, err := apphost.New(d.app, apphost.Options{Observers: []kernel.Observer{d.keeper, d.syncer}})
					if err != nil {
						t.Fatal(err)
					}
					if tc.visit {
						if _, err := host.Dashboard.Visit(ctx); err != nil {
							t.Fatal(err)
						}
					}
					if tc.check {
						if _, err := host.Notifications.Check(ctx); err != nil {
							t.Fatal(err)
						}
					}
					if err := d.keeper.Save(ctx); err != nil {
						t.Fatal(err)
					}
				}
				open(a)
				open(b)

				syncAndExpectDone("opened-1", a)
				syncAndExpectDone("opened-1", b)
				syncAndExpectDone("opened-2", a)
				syncAndExpectDone("opened-2", b)
			})
		})
	}
}

// Alerts seen or dismissed on one device merge automatically onto the other device without conflict.
func TestAlertsSeenAndDismissedMergeAcrossDevicesWithoutConflict(t *testing.T) {
	r2WithTimeout(t, 40*time.Second, func(ctx context.Context) {
		srv := newR2ServerWay(t, false)
		a := bootR2Device(t, ctx, srv, "al-a", r2BootOpts{setPasscode: true})
		if err := a.app.PutAccount(edgeAccount("acc", "Main", 10000)); err != nil {
			t.Fatal(err)
		}
		a.signInAndStart(ctx, srv, "alertsmerge", true, "")
		b := bootR2Device(t, ctx, srv, "al-b", r2BootOpts{setPasscode: true})
		b.signInAndStart(ctx, srv, "alertsmerge", false, r2ServerWorkspaceID(t, ctx, a))

		hostA, err := apphost.New(a.app, apphost.Options{Observers: []kernel.Observer{a.keeper, a.syncer}})
		if err != nil {
			t.Fatal(err)
		}
		hostB, err := apphost.New(b.app, apphost.Options{Observers: []kernel.Observer{b.keeper, b.syncer}})
		if err != nil {
			t.Fatal(err)
		}

		// Seed two shared alerts and sync them to both devices.
		for _, id := range []string{"shared-read", "shared-dismiss"} {
			if _, err := hostA.Notifications.Post(ctx, notifications.Note{
				ID: id, Severity: notifications.Info, Title: copytext.Plain(id),
			}); err != nil {
				t.Fatal(err)
			}
		}
		for _, d := range []*r2Device{a, b} {
			if err := d.keeper.Save(ctx); err != nil {
				t.Fatal(err)
			}
			if err := d.syncer.SyncNow(ctx); err != nil {
				t.Fatal(err)
			}
		}

		// Offline: A marks shared-read as read, dismisses shared-dismiss, and posts note-a.
		if _, err := hostA.Notifications.SetRead(ctx, true, "shared-read"); err != nil {
			t.Fatal(err)
		}
		if _, err := hostA.Notifications.Dismiss(ctx, "shared-dismiss"); err != nil {
			t.Fatal(err)
		}
		if _, err := hostA.Notifications.Post(ctx, notifications.Note{
			ID: "note-a", Severity: notifications.Info, Title: copytext.Plain("Note A"),
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := hostA.Notifications.Visit(ctx); err != nil {
			t.Fatal(err)
		}

		// Offline: B posts note-b and visits alerts (without seeing A's changes).
		if _, err := hostB.Notifications.Post(ctx, notifications.Note{
			ID: "note-b", Severity: notifications.Warning, Title: copytext.Plain("Note B"),
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := hostB.Notifications.Visit(ctx); err != nil {
			t.Fatal(err)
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

		// Both devices should have note-a, note-b, and shared-read (read=true), and NOT shared-dismiss.
		for name, host := range map[string]*apphost.Host{"A": hostA, "B": hostB} {
			board, err := host.Notifications.Alerts(ctx, notifications.View{})
			if err != nil {
				t.Fatal(err)
			}
			byID := make(map[string]notifications.Alert)
			for _, g := range board.Groups {
				for _, e := range g.Entries {
					for _, it := range e.Alerts {
						byID[it.ID] = it
					}
				}
			}
			if _, ok := byID["shared-dismiss"]; ok {
				t.Errorf("%s: dismissed alert came back: %+v", name, byID)
			}
			sr, ok := byID["shared-read"]
			if !ok || !sr.Read {
				t.Errorf("%s: shared-read want present and Read=true, got %+v (ok=%v)", name, sr, ok)
			}
			if _, ok := byID["note-a"]; !ok {
				t.Errorf("%s: note-a missing", name)
			}
			if _, ok := byID["note-b"]; !ok {
				t.Errorf("%s: note-b missing", name)
			}
		}
	})
}

// Verify visit timestamps belong strictly to the device.
func TestVisitKeysAreDeviceOnly(t *testing.T) {
	for _, key := range []string{"cashflux:visit:lastOpen", "cashflux:visit:baseline", "cashflux:notify:lastSeen"} {
		if !appstate.OfDevice(key) {
			t.Errorf("appstate.OfDevice(%q) = false, want true", key)
		}
	}
}

// When a conflict only touches KV/layout data, Conflict().Differences still describes what kind of thing differs.
func TestConflictAlwaysExplainsWhatDiffers(t *testing.T) {
	r2WithTimeout(t, 40*time.Second, func(ctx context.Context) {
		srv := newR2ServerWay(t, false)
		a := bootR2Device(t, ctx, srv, "kv-a", r2BootOpts{setPasscode: true})
		if err := a.app.PutAccount(edgeAccount("acc", "Main", 10000)); err != nil {
			t.Fatal(err)
		}
		a.signInAndStart(ctx, srv, "kvdiff", true, "")
		b := bootR2Device(t, ctx, srv, "kv-b", r2BootOpts{setPasscode: true})
		b.signInAndStart(ctx, srv, "kvdiff", false, r2ServerWorkspaceID(t, ctx, a))

		for _, d := range []*r2Device{a, b} {
			if err := d.syncer.SyncNow(ctx); err != nil {
				t.Fatal(err)
			}
		}

		// Both devices edit the dashboard layout KV value offline to trigger a non-typed conflict.
		if err := a.app.SetKV("cashflux:layout", `{"order":["a","b"]}`); err != nil {
			t.Fatal(err)
		}
		a.keeper.Committed(ctx, kernel.Receipt{Command: "dashboard.layout"})
		if err := a.keeper.Save(ctx); err != nil {
			t.Fatal(err)
		}
		if err := b.app.SetKV("cashflux:layout", `{"order":["b","a"]}`); err != nil {
			t.Fatal(err)
		}
		b.keeper.Committed(ctx, kernel.Receipt{Command: "dashboard.layout"})
		if err := b.keeper.Save(ctx); err != nil {
			t.Fatal(err)
		}

		if err := a.syncer.SyncNow(ctx); err != nil {
			t.Fatal(err)
		}
		_ = b.syncer.SyncNow(ctx)
		st, err := b.syncer.SyncStatus(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if st.State != settings.SyncConflict {
			t.Fatalf("want conflict on B, got %q", st.State)
		}
		c, err := b.syncer.Conflict(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(c.Differences) == 0 {
			t.Fatalf("Conflict().Differences is empty during layout conflict: %+v", c)
		}
		if c.Differences[0].Record != "layout" || c.Differences[0].Name == "" {
			t.Errorf("want layout difference, got %+v", c.Differences)
		}
	})
}
