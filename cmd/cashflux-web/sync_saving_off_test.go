// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/artifactstore"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/lock"
	"github.com/monstercameron/CashFlux/internal/websync"
)

type lateDeviceCopies struct{ of **device.Device }

func (c lateDeviceCopies) KeepSample(ctx context.Context, sampleJSON []byte) error {
	return (*c.of).KeepSample(ctx, sampleJSON)
}

func (c lateDeviceCopies) KeepSyncCopies(ctx context.Context, localJSON, serverJSON []byte) error {
	return (*c.of).KeepSyncCopies(ctx, localJSON, serverJSON)
}

// TestMainSavingOffSyncNeverCrashes reproduces what cmd/cashflux-web/main.go builds
// for a preview that starts empty: a nil *lock.Lock, nil Drawer, nil Cipher, empty
// connection.Tab, and AllowUpload: false. Every method of settings.Sync (and
// host.Settings.Page) must answer cleanly without panicking or hanging.
//
// On 43dd6166f this fails with a nil-pointer panic because main.go passes a typed
// (*lock.Lock)(nil) into websync.Options.Lock (making s.o.Lock != nil inside websync),
// crashing Settings and Plans while saving is off (review-2 A11).
func TestMainSavingOffSyncNeverCrashes(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	done := make(chan struct{})
	go func() {
		defer close(done)

		state, err := appstate.New(io.Discard, true)
		if err != nil {
			t.Errorf("appstate.New: %v", err)
			return
		}
		if err := state.SetKV("cashflux:sampleActive", "1"); err != nil {
			t.Errorf("SetKV sampleActive: %v", err)
			return
		}

		// Mirror main.go without saving verbatim.
		devices := device.Options{}
		var passcode *lock.Lock
		var here *device.Device
		var host *apphost.Host
		var syncCipher websync.Cipher
		signIn := connection.NewTab(connection.Ports{})

		syncer := newWebSync(websync.Options{
			App:         state,
			Tab:         signIn,
			Drawer:      devices.Drawer,
			Lock:        passcode,
			Cipher:      syncCipher,
			Copies:      lateDeviceCopies{&here},
			CanEdit:     func() bool { return canEditHost(host) },
			AllowUpload: false,
			SameSite:    "https://app.example",
		})
		if syncer != nil {
			t.Cleanup(syncer.Close)
			devices.Sync = syncer
			devices.Observers = []kernel.Observer{syncer}
		}
		here = device.New(state, devices)
		host, err = apphost.New(state, apphost.Options{
			Observers: devices.Observers,
			Files:     artifactstore.NewMemoryFiles(state.ClockNow),
			Settings:  here,
			Device:    device.NewPeople(devices.Drawer),
		})
		if err != nil {
			t.Errorf("apphost.New: %v", err)
			return
		}

		var syncAPI settings.Sync = host.Settings
		checks := []struct {
			name string
			call func()
		}{
			{"Settings.Page", func() { _, _ = host.Settings.Page(ctx) }},
			{"SyncStatus", func() { _, _ = syncAPI.SyncStatus(ctx) }},
			{"SyncNow", func() { _ = syncAPI.SyncNow(ctx) }},
			{"FindServer", func() { _ = syncAPI.FindServer(ctx, "https://sync.example") }},
			{"SignIn", func() { _ = syncAPI.SignIn(ctx, settings.SignInDraft{Name: "ana", Password: "correct-horse-battery"}) }},
			{"StartSync", func() { _ = syncAPI.StartSync(ctx, "") }},
			{"Unlock", func() { _ = syncAPI.Unlock(ctx, "passcode") }},
			{"Conflict", func() { _, _ = syncAPI.Conflict(ctx) }},
			{"Resolve", func() { _ = syncAPI.Resolve(ctx, "c-1", settings.ResolveCombine) }},
			{"SignOut", func() { _, _ = syncAPI.SignOut(ctx) }},
			{"SignOutDevice", func() { _ = syncAPI.SignOutDevice(ctx, "dev-1") }},
			{"SetPassword", func() {
				_ = syncAPI.SetPassword(ctx, settings.PasswordDraft{Old: "old-pass-1234", New: "new-pass-12345"})
			}},
			{"StopSync", func() { _ = syncAPI.StopSync(ctx) }},
			{"DeleteServerCopy", func() { _ = syncAPI.DeleteServerCopy(ctx, "Household") }},
			{"Plan", func() { _, _ = syncAPI.Plan(ctx) }},
		}

		for _, tc := range checks {
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Errorf("%s panicked with saving off: %v", tc.name, r)
					}
				}()
				tc.call()
			}()
		}
	}()

	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("TestMainSavingOffSyncNeverCrashes timed out (possible deadlock)")
	}
}
