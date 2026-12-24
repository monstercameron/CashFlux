// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
)

// A household of a few years, and an import of thousands of payments, are larger than the server takes as
// one change. Both have to reach it, and from there the other devices.
func TestALargeHouseholdReachesTheServer(t *testing.T) {
	forBothWays(t, testALargeHouseholdReachesTheServer)
}

func testALargeHouseholdReachesTheServer(t *testing.T, useWire bool) {
	const many = 2500
	ctx, srv := t.Context(), newRealSyncServer(t, useWire)
	buy := func(app *appstate.App, prefix string) {
		for i := range many {
			if err := app.Store().PutTransaction(domain.Transaction{
				ID: fmt.Sprintf("%s-%d", prefix, i), AccountID: "acc-1", Date: time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC),
				Amount: money.New(int64(-100-i), "USD"), Payee: "A shop", Desc: strings.Repeat("what was bought there ", 15),
			}); err != nil {
				t.Fatal(err)
			}
		}
	}
	signedIn := func(name string, fresh bool) *realDeviceRig {
		rig := newRealDeviceRig(t, srv, name, true)
		if err := rig.syncer.FindServer(ctx, srv.secure.URL); err != nil {
			t.Fatal(err)
		}
		if err := rig.syncer.SignIn(ctx, settings.SignInDraft{Name: "large", Password: realPassword, New: fresh}); err != nil {
			t.Fatal(err)
		}
		if err := rig.syncer.Unlock(ctx, realPasscode); err != nil {
			t.Fatal(err)
		}
		return rig
	}
	arrived := func(rig *realDeviceRig, prefix string) {
		t.Helper()
		for i := range many {
			if _, ok, err := rig.app.Store().GetTransaction(fmt.Sprintf("%s-%d", prefix, i)); err != nil || !ok {
				t.Fatalf("payment %s-%d did not arrive (%v)", prefix, i, err)
			}
		}
	}

	first := signedIn("dev-first", true)
	putTestAccount(t, first.app, "acc-1", "Checking", 10000, "USD")
	buy(first.app, "old")
	if err := first.syncer.StartSync(ctx, ""); err != nil {
		t.Fatalf("the first sync: %v", err)
	}
	second := signedIn("dev-second", false)
	there := waitServerHouseholds(t, ctx, second)
	if len(there) != 1 {
		t.Fatalf("the second device sees %d households", len(there))
	}
	if err := second.syncer.StartSync(ctx, there[0].ID); err != nil {
		t.Fatalf("the second device: %v", err)
	}
	arrived(second, "old")

	buy(first.app, "new")
	first.syncer.Committed(ctx, kernel.Receipt{Command: "transactions.import"})
	for _, rig := range []*realDeviceRig{first, second} {
		if err := rig.syncer.SyncNow(ctx); err != nil {
			t.Fatalf("after the import: %v", err)
		}
	}
	arrived(second, "new")
}
