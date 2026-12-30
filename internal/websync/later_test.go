// SPDX-License-Identifier: MIT

package websync_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/websync"
)

// The app gives sync a device.Later, as the tests here do. Sync asks it for the copies that it keeps before
// something from another device replaces what is here, and goes on without them where they are missing.
func TestTheDeviceOfTheAppKeepsEveryCopyThatSyncAsksFor(t *testing.T) {
	var of any = device.Later{}
	for name, has := range map[string]func() bool{
		"the household":              func() bool { _, ok := of.(websync.SyncHousehold); return ok },
		"both sides of a question":   func() bool { _, ok := of.(websync.Copies); return ok },
		"the sides of each question": func() bool { _, ok := of.(websync.ConflictSyncCopies); return ok },
		"a copy for each day":        func() bool { _, ok := of.(websync.DailySyncCopies); return ok },
		"what a copy replaces":       func() bool { _, ok := of.(websync.ReplacedSyncCopies); return ok },
		"copy and change in one":     func() bool { _, ok := of.(websync.ReplacedSyncCopyApplier); return ok },
	} {
		if !has() {
			t.Errorf("sync would do without a word without %s", name)
		}
	}
}
