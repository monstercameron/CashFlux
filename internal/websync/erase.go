// SPDX-License-Identifier: MIT

package websync

import (
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/device"
)

var _ device.Remembers = (*Sync)(nil)

// Kept implements device.Remembers for all households of this device.
func (s *Sync) Kept() ([]string, error) {
	books, err := s.syncedBooks()
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	names := []string{outboxKey, s.stateKeyFor(s.activeBook)}
	s.mu.Unlock()
	for id, st := range books {
		scope := scopeHash(conflictcheckpoint.Scope{ServerID: st.Server.ID, AccountID: st.AccountID, WorkspaceID: st.WorkspaceID})
		names = append(names, s.stateKeyFor(id), cursorPrefix+scope, conflictPrefix+scope, settledPrefix+scope, unsentPrefix+scope)
	}
	return names, nil
}

// erased forgets what this window knows of the households that are no longer on the device.
func (s *Sync) erased() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.persisted, s.stateKnown, s.passcode, s.engine = persistedState{}, false, "", nil
	s.clearLabelCacheLocked()
}
