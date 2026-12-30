// SPDX-License-Identifier: MIT

package update

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// Start decides when a version counts as started: its page is drawn, and the household was read or has a
// reason not to open that no version before would change. Nothing may be saved earlier, because until then
// the version before can come back, and it could not read what this one writes (#755).
type Start struct {
	StartOptions
	look  chan struct{} // has something in it when the household has to be looked at again
	ready chan struct{} // closed once this version may save
}

// StartOptions are what a Start needs from the app.
type StartOptions struct {
	// Status says how it is with the household. Nil means that this window saves nothing, so that only the
	// page counts.
	Status func() settings.SavingStatus
	// Lacks reports whether the household was damaged when it was opened and something may be missing.
	// Nil means nothing is missing.
	Lacks func() bool
	// CanAsk gives windows another version when that one may be able to open the household, and reports
	// whether it did. The page is loaded again then. damaged says that this one could not read the household.
	CanAsk func(damaged bool) bool
	// Note notes that this version works. It returns when that is done.
	Note func()
}

// NewStart returns a Start that waits for Drawn.
func NewStart(o StartOptions) *Start {
	return &Start{StartOptions: o, look: make(chan struct{}, 1), ready: make(chan struct{})}
}

// Look says that the status of the household has changed. It never waits.
func (s *Start) Look() {
	select {
	case s.look <- struct{}{}:
	default:
	}
}

// Drawn says that the page is there. It returns when this version has started, when windows get another one,
// or when ctx ends. It is called once.
func (s *Start) Drawn(ctx context.Context) {
	for s.Status != nil {
		status := s.Status()
		lacks := status.State != settings.SavingUnopened && s.Lacks != nil && s.Lacks()
		found := judge(status, lacks)
		if found == opened {
			break
		}
		if found != undecided {
			if s.CanAsk(found == damaged) {
				return // the page is loaded again
			}
			break
		}
		select {
		case <-s.look:
		case <-ctx.Done():
			return
		}
	}
	s.Note()
	close(s.ready)
}

// Ready returns when this version may save, and with an error only when ctx ends before.
func (s *Start) Ready(ctx context.Context) error {
	select {
	case <-s.ready:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// verdict is what the status of the household says about this version.
type verdict int

const (
	// undecided means that the household can still open here, such as once the person has entered the
	// passcode, or that the device did not hand it out. Neither is the fault of a version.
	undecided verdict = iota
	opened
	// damaged means that this version could not read all of it. The one before may be able to.
	damaged
	// foreign means that it belongs to another version or to a server.
	foreign
)

func judge(status settings.SavingStatus, lacks bool) verdict {
	if status.State != settings.SavingUnopened {
		if lacks {
			return damaged
		}
		return opened
	}
	switch status.Trouble {
	case settings.TroubleDamaged, settings.TroubleMissing, settings.TroubleUnusable:
		return damaged
	case settings.TroubleNewer, settings.TroubleEarlier, settings.TroubleServer, settings.TroubleOwner:
		return foreign
	}
	return undecided
}
