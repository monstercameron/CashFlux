// SPDX-License-Identifier: MIT

package syncstate

import (
	"testing"
	"time"
)

func TestFirstRound(t *testing.T) {
	start := time.Date(2026, 3, 1, 8, 0, 0, 0, time.UTC)
	for name, tt := range map[string]struct {
		noted  SyncPhase
		status SyncPhase
		after  time.Duration // since the first question
		want   time.Duration
	}{
		"just opened":                     {status: PhaseLocal, want: 30 * time.Second},
		"under way":                       {noted: PhaseSyncing, status: PhaseSyncing, after: 10 * time.Second, want: 20 * time.Second},
		"everything came in":              {noted: PhaseSynced, status: PhaseSynced},
		"no connection":                   {noted: PhaseOffline, status: PhaseOffline},
		"an error is tried again":         {noted: PhaseError, status: PhaseError, after: 29 * time.Second, want: time.Second},
		"no answer":                       {noted: PhaseError, status: PhaseError, after: 30 * time.Second},
		"long ago":                        {status: PhaseSyncing, after: time.Hour},
		"two copies in conflict":          {noted: PhaseConflict, status: PhaseConflict, after: time.Hour, want: 30 * time.Second},
		"locked":                          {status: PhaseLocked, after: time.Hour, want: 30 * time.Second},
		"another passcode":                {status: PhaseLockedDifferentPasscode, after: time.Hour, want: 30 * time.Second},
		"no passcode yet":                 {status: PhaseNeedsDataProtection, after: time.Hour, want: 30 * time.Second},
		"newer version on another device": {status: PhaseNewerApp, after: time.Hour, want: 30 * time.Second},
		"in, with a decision to make":     {noted: PhaseSynced, status: PhaseRebind},
		"nobody knows whose it is":        {status: PhaseIdentityUnknown, after: time.Minute},
	} {
		now := start
		round := FirstRound{Patience: 30 * time.Second, Now: func() time.Time { return now }}
		round.Wait("")
		round.Note(tt.noted)
		now = start.Add(tt.after)
		if got := round.Wait(string(tt.status)); got != tt.want {
			t.Errorf("%s: wait %v, want %v", name, got, tt.want)
		}
	}

	// One round is enough, whatever comes after it.
	round := FirstRound{Patience: 30 * time.Second}
	round.Note(PhaseSynced)
	round.Note(PhaseError)
	if !round.Heard() {
		t.Error("forgot what came in")
	}
	if got := round.Wait(string(PhaseConflict)); got != 0 {
		t.Errorf("waiting again for %v", got)
	}
	// Without an answer the wait ends too, and a later round can still bring everything.
	round = FirstRound{Patience: 30 * time.Second}
	round.Note(PhaseOffline)
	if round.Heard() || round.Wait(string(PhaseOffline)) != 0 {
		t.Error("no connection is an answer")
	}
	round.Note(PhaseSynced)
	if !round.Heard() {
		t.Error("the connection came back")
	}
	round = FirstRound{Patience: time.Hour}
	if got := round.Wait(""); got <= 0 || got > time.Hour {
		t.Errorf("by the clock of the device: %v", got)
	}
	if got := new(FirstRound).Wait(""); got != 0 {
		t.Errorf("the zero value waits %v", got)
	}
}
