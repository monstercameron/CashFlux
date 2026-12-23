// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/applock"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/browserstore"
)

func TestHydrateFromPasscodeUnreadableEnvelopeQuarantinesOffCallback(t *testing.T) {
	solp22Storage(t)
	prevApp := appstate.Default
	prevLock := browserstore.GetString(appLockKey)
	prevPasscode := activePasscode
	prevPending := pendingEnvelopeRaw
	prevQuarantined, prevQuarantinePending := datasetQuarantined, quarantinePending
	prevQuarantineRaw, prevQuarantineAvailable := quarantineRaw, quarantineAvailable
	prevHydrated, prevHadLocal := hydrationSucceeded, hadLocalDataset
	prevRead := quarantineReadRecord

	recKey := recordWorkspacePrefix(recordWorkspace()) + "gen-corrupt:0"
	prevRec := browserstore.GetString(recKey)
	oldQKeys := map[string]bool{}
	for _, k := range browserstore.Keys() {
		if strings.HasPrefix(k, quarantinePrefix) {
			oldQKeys[k] = true
		}
	}
	t.Cleanup(func() {
		quarantineReadRecord = prevRead
		appstate.Default = prevApp
		activePasscode = prevPasscode
		pendingEnvelopeRaw = prevPending
		datasetQuarantined, quarantinePending = prevQuarantined, prevQuarantinePending
		quarantineRaw, quarantineAvailable = prevQuarantineRaw, prevQuarantineAvailable
		hydrationSucceeded, hadLocalDataset = prevHydrated, prevHadLocal
		browserstore.SetMemory(appLockKey, prevLock)
		if prevRec == "" {
			browserstore.Remove(recKey)
		} else {
			browserstore.SetMemory(recKey, prevRec)
		}
		for _, k := range browserstore.Keys() {
			if strings.HasPrefix(k, quarantinePrefix) && !oldQKeys[k] {
				browserstore.Remove(k)
			}
		}
	})

	a, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatalf("appstate.New: %v", err)
	}
	t.Cleanup(func() { _ = a.Store().Close() })
	appstate.Default = a

	saveAppLock(applock.Config{}.WithPasscode("correct", "unreadable-env-salt", 0, ""))
	browserstore.SetMemory(recKey, `{"table":"appkv","id":"k","after":"v"}`)

	const corruptBytes = "not-a-valid-cryptobox-envelope"
	pendingEnvelopeRaw = corruptBytes
	datasetQuarantined, quarantinePending, quarantineAvailable = false, false, false
	quarantineRaw = ""
	hydrationSucceeded, hadLocalDataset = false, true

	readStarted := make(chan struct{}, 1)
	readRelease := make(chan struct{})
	var blockedSync atomic.Bool
	quarantineReadRecord = func(key string) (string, bool, error) {
		select {
		case readStarted <- struct{}{}:
		default:
		}
		select {
		case <-readRelease:
		case <-time.After(1500 * time.Millisecond):
			blockedSync.Store(true)
		}
		return browserstore.GetString(key), browserstore.GetString(key) != "", nil
	}

	doneCh := make(chan error, 1)
	hydrateFromPasscodeThen("correct", func(err error) {
		doneCh <- err
	})

	if blockedSync.Load() {
		t.Fatal("hydrateFromPasscodeThen called quarantine storage read synchronously on the unlock callback")
	}

	// While quarantine is still running asynchronously, autosave MUST remain blocked
	// so nothing can overwrite the unreadable dataset before recovery finishes.
	if !autosaveBlocked() {
		t.Fatal("autosave was unblocked before unreadable envelope quarantine finished")
	}

	select {
	case <-readStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("expected quarantineDataset to read journal records asynchronously in a goroutine")
	}
	close(readRelease)

	select {
	case err := <-doneCh:
		if err == nil {
			t.Fatal("expected error for unreadable envelope, got nil")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("expected hydrateFromPasscodeThen done callback after async quarantine")
	}

	if !strings.Contains(quarantineRaw, corruptBytes) {
		t.Fatalf("quarantineRaw did not retain the unreadable envelope bytes: %q", quarantineRaw)
	}
	if !quarantineAvailable {
		t.Fatal("quarantineAvailable is false after unreadable envelope quarantine")
	}
	if pendingEnvelopeRaw != "" {
		t.Fatalf("pendingEnvelopeRaw was not cleared: %q", pendingEnvelopeRaw)
	}
	deadline := time.Now().Add(3 * time.Second)
	for !datasetQuarantined && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !datasetQuarantined {
		t.Fatal("datasetQuarantined did not become true after RetainRecovery committed")
	}
}
