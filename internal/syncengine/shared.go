// SPDX-License-Identifier: MIT

package syncengine

import "github.com/monstercameron/CashFlux/internal/store"

// sharedState reads the outbox without what belongs to this device alone. An earlier version of the app
// may have queued it.
type sharedState struct {
	StateStore
	forOthers func([]store.RecordChange) []store.RecordChange
}

func (s sharedState) LoadOutbox() ([]OutboxEntry, error) {
	saved, err := s.StateStore.LoadOutbox()
	if err != nil {
		return nil, err
	}
	out := make([]OutboxEntry, 0, len(saved))
	for _, entry := range saved {
		if entry.Kind == BatchKindRecords {
			if entry.Changes = s.forOthers(entry.Changes); len(entry.Changes) == 0 {
				continue
			}
		} else if len(entry.ResolvedChanges) > 0 {
			entry.ResolvedChanges = s.forOthers(entry.ResolvedChanges)
		}
		out = append(out, entry)
	}
	return out, nil
}
