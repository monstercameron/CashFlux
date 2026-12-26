// SPDX-License-Identifier: MIT

package websync

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/syncstate"
)

func TestMapPhase(t *testing.T) {
	cases := []struct {
		phase syncstate.SyncPhase
		want  settings.SyncState
	}{
		{syncstate.PhaseLocal, settings.SyncDone},
		{syncstate.PhaseSynced, settings.SyncDone},
		{"", settings.SyncRunning},
		{syncstate.PhaseSyncing, settings.SyncRunning},
		{syncstate.PhaseOffline, settings.SyncOffline},
		{syncstate.PhaseConflict, settings.SyncConflict},
		{syncstate.PhaseLocked, settings.SyncLocked},
		{syncstate.PhaseNeedsDataProtection, settings.SyncLocked},
		{syncstate.PhaseLockedDifferentPasscode, settings.SyncOtherCode},
		{syncstate.PhaseRebind, settings.SyncOther},
		{syncstate.PhaseIdentityUnknown, settings.SyncSignedOut},
		{syncstate.PhaseSampleData, settings.SyncSample},
		{syncstate.PhaseWorkspaceDeleted, settings.SyncFailed},
		{syncstate.PhaseError, settings.SyncFailed},
	}
	for _, tc := range cases {
		if got := mapPhase(tc.phase); got != tc.want {
			t.Errorf("mapPhase(%q) = %q, want %q", tc.phase, got, tc.want)
		}
	}
}
