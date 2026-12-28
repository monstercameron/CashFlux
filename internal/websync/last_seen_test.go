// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// The page writes times as they come. When a device was last seen comes from the server, with the
// server's hours, and is wanted in those of the clock here.
func TestWhenADeviceWasSeenIsInTheHoursOfThisClock(t *testing.T) {
	srv := newEdgeServer()
	seen := srv.devices[0].Last
	srv.devices[0].Last = seen.In(time.FixedZone("the server's", -8*3600))
	r := newEdgeRig(t, srv, 10000, "dev-seen") // whose clock is in UTC
	r.startSync(t, "")
	var status settings.SyncStatus
	for end := time.Now().Add(5 * time.Second); len(status.Devices) == 0 && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		var err error
		if status, err = r.api.SyncStatus(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if len(status.Devices) == 0 {
		t.Fatal("no devices")
	}
	if last := status.Devices[0].Last; !last.Equal(seen) || last.Hour() != seen.Hour() {
		t.Errorf("last seen %v, want %v", last, seen)
	}
}
