// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
	"github.com/monstercameron/CashFlux/internal/saved"
	"github.com/monstercameron/CashFlux/internal/store"
)

// recordingDevice returns an *device.Device wired directly to d.place (matching cmd/cashflux-web)
// so incremental journal writes use Place.AddWith.
func recordingDevice(d *r2Device) *device.Device {
	return device.New(d.app, device.Options{
		Drawer:     d.place,
		Lock:       d.lck,
		Sync:       d.syncer,
		KeepUnsent: d.syncer.KeepUnsent,
		Observers:  []kernel.Observer{d.keeper, d.syncer},
	})
}

var _ device.ValuesRecorder = (*keep.Place)(nil)
var _ func([]store.RecordChange) (bool, error) = (*keep.Place)(nil).Add

func hasPrefixKey(values map[string]string, prefix string) bool {
	for k := range values {
		if strings.HasPrefix(k, prefix) {
			return true
		}
	}
	return false
}

// TestJournalAndUnsentMoveTogether verifies that while sync is enabled (even while sign-in is
// unconfirmed/offline):
//  1. Saving an edit writes only the journal record(s) together with the unsent record in one
//     Disk.Write transaction (without rewriting the whole household snapshot).
//  2. Moving unsent changes into the outbox writes cashflux:websync-outbox and clears
//     cashflux:websync-unsent:* in one single Disk.Write transaction.
//  3. A failed move leaves both unsent and outbox untouched, and after recovery the peer receives
//     every change once.
func TestJournalAndUnsentMoveTogether(t *testing.T) {
	r2WithTimeout(t, 15*time.Second, func(ctx context.Context) {
		srv := newR2ServerWay(t, false)
		devA := bootR2Device(t, ctx, srv, "u763-a", r2BootOpts{setPasscode: true})
		recDev := recordingDevice(devA)
		if _, err := devA.keeper.Open(ctx, recDev); err != nil {
			t.Fatalf("reopen keeper with recordingDevice: %v", err)
		}
		if err := devA.app.PutAccount(edgeAccount("acc-1", "Base", 10000)); err != nil {
			t.Fatal(err)
		}
		devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
		if err := devA.keeper.Save(ctx); err != nil {
			t.Fatal(err)
		}
		devA.signInAndStart(ctx, srv, "u763-user", true, "")
		wsID := r2ServerWorkspaceID(t, ctx, devA)

		// Go offline (sign-in cannot be confirmed) and make two edits.
		devA.caller.setHook(func(context.Context, string) error {
			return errors.New("offline")
		})
		var (
			mu         sync.Mutex
			saveWrites []map[string]bool
		)
		devA.disk.setFailWrite(func(values map[string]string) error {
			keys := map[string]bool{}
			for k := range values {
				keys[k] = true
			}
			mu.Lock()
			saveWrites = append(saveWrites, keys)
			mu.Unlock()
			return nil
		})

		if err := devA.app.PutAccount(edgeAccount("acc-offline-1", "Offline One", 21000)); err != nil {
			t.Fatal(err)
		}
		devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
		if err := devA.keeper.Save(ctx); err != nil {
			t.Fatalf("save offline-1: %v", err)
		}
		if err := devA.app.PutAccount(edgeAccount("acc-offline-2", "Offline Two", 32000)); err != nil {
			t.Fatal(err)
		}
		devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
		if err := devA.keeper.Save(ctx); err != nil {
			t.Fatalf("save offline-2: %v", err)
		}

		// Both saves must have written journal records and cashflux:websync-unsent:* together
		// without rewriting the whole household snapshot.
		mu.Lock()
		gotSaves := append([]map[string]bool(nil), saveWrites...)
		mu.Unlock()
		if len(gotSaves) != 2 {
			t.Fatalf("expected 2 Disk.Write calls for 2 offline edits, got %d: %+v", len(gotSaves), gotSaves)
		}
		for i, keys := range gotSaves {
			hasJournal := false
			hasUnsent := false
			for k := range keys {
				if strings.HasPrefix(k, saved.RecordPrefix) {
					hasJournal = true
				}
				if strings.HasPrefix(k, "cashflux:websync-unsent:") {
					hasUnsent = true
				}
			}
			if !hasJournal || !hasUnsent || keys[saved.DatasetKey] {
				t.Fatalf("offline save %d keys=%v: want journal + unsent without full dataset", i, keys)
			}
		}

		// Come back online, fail the first outbox write, and verify neither unsent nor outbox changed.
		devA.caller.setHook(nil)
		var (
			moveWrites []map[string]bool
			failOnce   = true
		)
		devA.disk.setFailWrite(func(values map[string]string) error {
			keys := map[string]bool{}
			for k := range values {
				keys[k] = true
			}
			mu.Lock()
			moveWrites = append(moveWrites, keys)
			shouldFail := failOnce && keys["cashflux:websync-outbox"]
			if shouldFail {
				failOnce = false
			}
			mu.Unlock()
			if shouldFail {
				return errors.New("crash before commit")
			}
			return nil
		})
		if err := devA.syncer.SyncNow(ctx); err == nil {
			t.Fatal("expected SyncNow to fail when outbox write failed")
		}
		devA.disk.mu.Lock()
		unsentAfterFail := false
		for k, v := range devA.disk.values {
			if strings.HasPrefix(k, "cashflux:websync-unsent:") && v != "" {
				unsentAfterFail = true
			}
		}
		outboxAfterFail := devA.disk.values["cashflux:websync-outbox"]
		devA.disk.mu.Unlock()
		if !unsentAfterFail {
			t.Fatal("unsent record was cleared even though moving to outbox failed")
		}
		if outboxAfterFail != "" {
			t.Fatalf("outbox changed despite failed move: %s", outboxAfterFail)
		}

		// Check that the failed move tried to write outbox and unsent in one single transaction.
		mu.Lock()
		failedMoves := append([]map[string]bool(nil), moveWrites...)
		moveWrites = nil
		mu.Unlock()
		combinedFail := false
		for _, keys := range failedMoves {
			hasUnsent := false
			for k := range keys {
				if strings.HasPrefix(k, "cashflux:websync-unsent:") {
					hasUnsent = true
				}
			}
			if keys["cashflux:websync-outbox"] && hasUnsent {
				combinedFail = true
			}
		}
		if !combinedFail {
			t.Fatalf("move did not combine outbox and unsent into one Disk.Write: %+v", failedMoves)
		}

		// Retry SyncNow: outbox and unsent must move together once, and peer receives both accounts once.
		if err := devA.syncer.SyncNow(ctx); err != nil {
			t.Fatalf("retry SyncNow: %v", err)
		}
		mu.Lock()
		retryMoves := append([]map[string]bool(nil), moveWrites...)
		mu.Unlock()
		combinedOK := 0
		separateUnsent := 0
		for _, keys := range retryMoves {
			hasUnsent := false
			for k := range keys {
				if strings.HasPrefix(k, "cashflux:websync-unsent:") {
					hasUnsent = true
				}
			}
			if keys["cashflux:websync-outbox"] && hasUnsent {
				combinedOK++
			} else if hasUnsent {
				separateUnsent++
			}
		}
		if combinedOK != 1 || separateUnsent != 0 {
			t.Fatalf("expected 1 combined outbox+unsent write and 0 separate unsent writes, got combined=%d separate=%d writes=%+v", combinedOK, separateUnsent, retryMoves)
		}

		devB := bootR2Device(t, ctx, srv, "u763-b", r2BootOpts{setPasscode: true})
		devB.signInAndStart(ctx, srv, "u763-user", false, wsID)
		gotB := accountIDsAndBalances(devB.app)
		if gotB["acc-1"] != 10000 || gotB["acc-offline-1"] != 21000 || gotB["acc-offline-2"] != 32000 {
			t.Fatalf("peer missing offline accounts after recovery: %v", gotB)
		}
	})
}

// TestOfflineEditSendsWhenSignInIsConfirmed verifies issue #763 on the new app: when the app opens
// while sign-in is not confirmed yet, an edit saved on the device is sent automatically once
// connection.Tab confirms sign-in and calls NotifyAuthChanged.
func TestOfflineEditSendsWhenSignInIsConfirmed(t *testing.T) {
	r2WithTimeout(t, 15*time.Second, func(ctx context.Context) {
		srv := newR2ServerWay(t, false)
		diskA := newR2Disk()
		ckA := &r2ConnKeeper{}
		devA := bootR2Device(t, ctx, srv, "u763-c-a", r2BootOpts{disk: diskA, ck: ckA, setPasscode: true})
		if err := devA.app.PutAccount(edgeAccount("acc-base", "Base", 10000)); err != nil {
			t.Fatal(err)
		}
		devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
		if err := devA.keeper.Save(ctx); err != nil {
			t.Fatal(err)
		}
		devA.signInAndStart(ctx, srv, "u763-c-user", true, "")
		wsID := r2ServerWorkspaceID(t, ctx, devA)
		jarA := devA.jar
		devA.syncer.Close()

		// Reopen offline (sign-in cannot be confirmed yet).
		reopened := bootR2Device(t, ctx, srv, "u763-c-a", r2BootOpts{disk: diskA, ck: ckA, jar: jarA, autoSync: true, startLocked: true})
		reopened.caller.setHook(func(context.Context, string) error {
			return errors.New("offline")
		})
		if err := reopened.lck.Unlock(ctx, r2Passcode); err != nil {
			t.Fatalf("lck.Unlock offline: %v", err)
		}
		if _, err := reopened.keeper.Open(ctx, reopened.dev); err != nil {
			t.Fatalf("keeper.Open offline: %v", err)
		}
		if err := reopened.syncer.Start(ctx); err != nil {
			t.Fatalf("syncer.Start offline: %v", err)
		}
		if err := reopened.app.PutAccount(edgeAccount("acc-unconfirmed", "Unconfirmed", 55500)); err != nil {
			t.Fatal(err)
		}
		reopened.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
		reopened.syncer.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
		if err := reopened.keeper.Save(ctx); err != nil {
			t.Fatalf("Save offline: %v", err)
		}
		// Let any Committed debounce timer fire while still offline so only NotifyAuthChanged triggers sync.
		time.Sleep(150 * time.Millisecond)
		reopened.disk.mu.Lock()
		hasUnsent := hasPrefixKey(reopened.disk.values, "cashflux:websync-unsent:")
		hasOutbox := reopened.disk.values["cashflux:websync-outbox"] != ""
		reopened.disk.mu.Unlock()
		if !hasUnsent && !hasOutbox {
			t.Fatalf("offline edit was neither in unsent nor outbox while sign-in was %q", reopened.tab.Now().Kind)
		}
		if reopened.tab.Now().Kind == connection.SignedIn {
			t.Fatalf("expected unconfirmed sign-in while offline, got %q", reopened.tab.Now().Kind)
		}

		// Restore network and confirm sign-in (NotifyAuthChanged fires when Tab transitions to SignedIn).
		reopened.caller.setHook(nil)
		if _, err := reopened.tab.Check(ctx); err != nil {
			t.Fatalf("tab.Check after reconnect: %v", err)
		}
		reopened.syncer.NotifyAuthChanged()

		// Second device must see the change without any manual SyncNow on reopened.
		devB := bootR2Device(t, ctx, srv, "u763-c-b", r2BootOpts{setPasscode: true})
		devB.signInAndStart(ctx, srv, "u763-c-user", false, wsID)
		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) {
			if got := accountIDsAndBalances(devB.app); got["acc-unconfirmed"] == 55500 {
				return
			}
			time.Sleep(50 * time.Millisecond)
			_ = devB.syncer.SyncNow(ctx)
		}
		t.Fatalf("peer did not receive offline edit after sign-in confirmed: %v", accountIDsAndBalances(devB.app))
	})
}
