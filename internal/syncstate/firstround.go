// SPDX-License-Identifier: MIT

package syncstate

import "time"

// FirstRound holds back work that needs what other devices have sent, until the first sync after the
// app was opened has brought it. The zero value has no patience and holds nothing back.
type FirstRound struct {
	// Patience is how long to wait for a server that does not answer.
	Patience time.Duration
	// Now is the clock, or nil for that of the device.
	Now     func() time.Time
	since   time.Time
	heard   bool
	offline bool
}

// Note hears how a sync ended. The wait is over when everything has come in, and when there is no
// connection.
func (r *FirstRound) Note(phase SyncPhase) {
	switch phase {
	case PhaseSynced:
		r.heard = true
	case PhaseOffline:
		r.offline = true
	}
}

// Heard reports whether a sync has brought everything. When the wait was over without that, work that
// would go wrong without what is missing still has to wait.
func (r *FirstRound) Heard() bool { return r.heard }

// Wait returns how long to wait before asking again, or zero when the work can start. The first call
// starts the wait. status is the phase sync shows now: while it needs a person, because two copies are in
// conflict or this device cannot read what the server has, there is something it has not seen yet, and
// no time makes up for that.
func (r *FirstRound) Wait(status string) time.Duration {
	if r.heard || r.offline {
		return 0
	}
	now := time.Now
	if r.Now != nil {
		now = r.Now
	}
	if r.since.IsZero() {
		r.since = now()
	}
	switch NormalizePhase(status) {
	case PhaseConflict, PhaseLocked, PhaseLockedDifferentPasscode, PhaseNeedsDataProtection, PhaseNewerApp, PhaseWorkspaceDeleted:
		return r.Patience
	}
	return max(0, r.Patience-now().Sub(r.since))
}
