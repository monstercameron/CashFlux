// SPDX-License-Identifier: MIT

package websync_test

import (
	"io"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/websync"
)

func TestDailySafetyCopySavedBeforeFirstCombineOfDay(t *testing.T) {
	ctx := t.Context()
	now := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)

	r1 := newEdgeRig(t, nil, 10000, "dev-dc1")
	r1.startSync(t, "")
	wsID := r1.srv.onlyWorkspaceID(t)

	app2, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	app2.SetClock(func() time.Time { return now })
	drawer2 := newEdgeDrawer()
	dev2 := device.New(app2, device.Options{Drawer: drawer2})
	sync2 := websync.New(websync.Options{
		App:         app2,
		Tab:         newEdgeTab(r1.srv),
		Drawer:      drawer2,
		Lock:        &edgeLock{on: true, passcode: "secret-pass"},
		Cipher:      edgeCipher{},
		Copies:      dev2,
		AllowUpload: true,
		DeviceID:    "dev-dc2",
		After:       func(time.Duration, func()) {},
		Now:         func() time.Time { return now },
	})
	t.Cleanup(sync2.Close)

	if err := sync2.FindServer(ctx, "https://sync.example"); err != nil {
		t.Fatalf("FindServer: %v", err)
	}
	if err := sync2.SignIn(ctx, settings.SignInDraft{Name: "ana", Password: "correct-horse-battery"}); err != nil {
		t.Fatalf("SignIn: %v", err)
	}
	if err := sync2.Unlock(ctx, "secret-pass"); err != nil {
		t.Fatalf("Unlock: %v", err)
	}
	if err := sync2.StartSync(ctx, wsID); err != nil {
		t.Fatalf("StartSync: %v", err)
	}

	// Device 1 sends two changes on day 1; only the first combination should save a daily copy.
	if err := r1.app.PutAccount(edgeAccount("acc-rem-1", "Remote 1", 1100)); err != nil {
		t.Fatal(err)
	}
	r1.syncer.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
	if err := r1.api.SyncNow(ctx); err != nil {
		t.Fatalf("r1 push 1: %v", err)
	}
	if err := sync2.SyncNow(ctx); err != nil {
		t.Fatalf("sync2 pull 1: %v", err)
	}

	now = now.Add(2 * time.Hour)
	if err := r1.app.PutAccount(edgeAccount("acc-rem-2", "Remote 2", 2200)); err != nil {
		t.Fatal(err)
	}
	r1.syncer.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
	if err := r1.api.SyncNow(ctx); err != nil {
		t.Fatalf("r1 push 2: %v", err)
	}
	if err := sync2.SyncNow(ctx); err != nil {
		t.Fatalf("sync2 pull 2: %v", err)
	}

	safety, err := dev2.Safety(ctx)
	if err != nil {
		t.Fatalf("dev2.Safety: %v", err)
	}
	syncCopies := 0
	for _, c := range safety.Copies {
		if c.Why == settings.CopySync {
			syncCopies++
		}
	}
	if syncCopies != 1 {
		t.Fatalf("day 1 syncCopies = %d, want 1 (%+v)", syncCopies, safety.Copies)
	}

	// Verify the copy holds the pre-combination state (before acc-rem-1 arrived).
	file, err := dev2.CopyFile(ctx, safety.Copies[0].ID)
	if err != nil {
		t.Fatalf("CopyFile: %v", err)
	}
	bal := datasetAccountBalances(t, file.Data)
	if _, had := bal["acc-rem-1"]; had {
		t.Fatalf("daily copy already contained incoming acc-rem-1: %v", bal)
	}
	if bal["acc-1"] != 10000 {
		t.Fatalf("daily copy missing base acc-1: %v", bal)
	}

	// Next day saves a second daily copy before combining.
	now = now.Add(24 * time.Hour)
	if err := r1.app.PutAccount(edgeAccount("acc-rem-3", "Remote 3", 3300)); err != nil {
		t.Fatal(err)
	}
	r1.syncer.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
	if err := r1.api.SyncNow(ctx); err != nil {
		t.Fatalf("r1 push 3: %v", err)
	}
	if err := sync2.SyncNow(ctx); err != nil {
		t.Fatalf("sync2 pull 3: %v", err)
	}
	safety, err = dev2.Safety(ctx)
	if err != nil {
		t.Fatalf("dev2.Safety day 2: %v", err)
	}
	syncCopies = 0
	for _, c := range safety.Copies {
		if c.Why == settings.CopySync {
			syncCopies++
		}
	}
	if syncCopies != 2 {
		t.Fatalf("day 2 syncCopies = %d, want 2 (%+v)", syncCopies, safety.Copies)
	}
}
