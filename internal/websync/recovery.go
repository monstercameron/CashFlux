// SPDX-License-Identifier: MIT

package websync

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/kernel/connection"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// RecoveryCode is the new code that the person has not saved yet.
func (s *Sync) RecoveryCode(context.Context) (settings.RecoveryCode, error) {
	if err := s.requireEdit(); err != nil {
		return settings.RecoveryCode{}, err
	}
	if s.lockLocked() {
		return settings.RecoveryCode{}, invalid("passcode", settings.ProblemPasscode)
	}
	return shownCode(s.o.Tab.Recovery()), nil
}

// RecoverySaved forgets the code that the person has seen, and not one that came meanwhile.
func (s *Sync) RecoverySaved(ctx context.Context, seen settings.RecoveryCode, saved bool) error {
	if err := s.requireEdit(); err != nil {
		return err
	}
	if seen.Code != "" && !saved {
		return invalid("saved", settings.ProblemCodeNotSaved)
	}
	if now := s.o.Tab.Recovery(); shownCode(now) == seen {
		s.o.Tab.RecoverySaved(now)
	}
	s.notify(ctx, "sync.recoverySaved")
	return nil
}

func shownCode(now connection.Recovery) settings.RecoveryCode {
	return settings.RecoveryCode{Server: displayServer(now.Server), Account: now.Account, Code: now.Code.Open()}
}

// tellRecovery lets the pages read again when a recovery code came, which can be after the answer that somebody waited
// for, or beside an error.
func (s *Sync) tellRecovery(ctx context.Context) {
	has := s.o.Tab.Now().Recovery
	s.mu.Lock()
	news := has != s.recoveryTold
	s.recoveryTold = has
	s.mu.Unlock()
	if !news {
		return
	}
	s.turn.Lock() // the form that asked for it hears first how that went
	s.turn.Unlock()
	s.notify(ctx, "sync.recoveryCode")
}
