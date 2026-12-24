// SPDX-License-Identifier: MIT

package settings_test

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// The page shows a warning for exactly these states, so one that moves here by mistake is noticed.
func TestSyncStatesThatWaitForAPerson(t *testing.T) {
	waits := map[settings.SyncState]bool{
		settings.SyncOff: false, settings.SyncSetup: false, settings.SyncDone: false, settings.SyncRunning: false,
		settings.SyncOffline: false, settings.SyncSample: false,
		settings.SyncConflict: true, settings.SyncLocked: true, settings.SyncOtherCode: true, settings.SyncOther: true,
		settings.SyncSignedOut: true, settings.SyncFailed: true,
	}
	for state, want := range waits {
		if got := state.Waits(); got != want {
			t.Errorf("%q waits: %v, want %v", state, got, want)
		}
	}
}

func TestChoicesGoUp(t *testing.T) {
	for name, choices := range map[string][]int{"ages": settings.AgeChoices(), "minutes": settings.LockMinutes()} {
		if !slices.IsSorted(choices) || len(slices.Compact(slices.Clone(choices))) != len(choices) {
			t.Errorf("%s are not in order, or one is there twice: %v", name, choices)
		}
	}
	if slices.Min(settings.AgeChoices()) <= 0 {
		t.Error("a balance cannot be old at once; AgeNever is a choice of its own")
	}
	if !slices.Contains(settings.LockMinutes(), 0) {
		t.Error("locking only when CashFlux is closed is missing")
	}
	// Nobody can change the choices for the next one who asks.
	settings.AgeChoices()[0], settings.LockMinutes()[0] = 1, 99
	if settings.AgeChoices()[0] != 7 || settings.LockMinutes()[0] != 0 {
		t.Error("the choices are shared")
	}
}
