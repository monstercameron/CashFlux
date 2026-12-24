// SPDX-License-Identifier: MIT

package syncengine

import (
	"fmt"

	"github.com/monstercameron/CashFlux/internal/store"
)

const (
	// maxRecordsPlain is how large the changes of one entry may be before they are sealed. The server takes
	// 1 MiB sealed (server.Config.BlobSyncChangeMaxBytes), and sealing makes them a third larger.
	maxRecordsPlain = 700 << 10
	// maxRequestPlain is how much goes into one request. It stays below syncrpc.MaxAppendBodyBytes after the
	// contents were sealed and written as text once more.
	maxRequestPlain = 16 << 20
)

// splitLarge returns the entries with each one that is too large for the server cut into parts. An
// import of a few thousand payments is such an entry. The parts have to be saved before they are sent, so
// that a second try sends the same ones. changed is false when there was nothing to cut.
func splitLarge(entries []OutboxEntry, limit int, nextID func() string) (out []OutboxEntry, changed bool, err error) {
	for _, entry := range entries {
		parts, err := partsOf(entry, limit)
		if err != nil {
			return nil, false, err
		}
		for i, changes := range parts {
			part := entry
			part.Changes = changes
			if i > 0 {
				part.ChangeID = nextID()
			}
			out = append(out, part)
		}
		changed = changed || len(parts) > 1
	}
	return out, changed, nil
}

// partsOf cuts the changes of an entry so that each part stays below limit. A single record is never cut.
func partsOf(entry OutboxEntry, limit int) ([][]store.RecordChange, error) {
	if entry.Kind != BatchKindRecords || len(entry.Changes) < 2 {
		return [][]store.RecordChange{entry.Changes}, nil
	}
	plain, err := entry.ToBatch().Encode()
	if err != nil {
		return nil, fmt.Errorf("measure change batch %s: %w", entry.ChangeID, err)
	}
	if len(plain) <= limit {
		return [][]store.RecordChange{entry.Changes}, nil
	}
	middle := len(entry.Changes) / 2
	var out [][]store.RecordChange
	for _, half := range [][]store.RecordChange{entry.Changes[:middle:middle], entry.Changes[middle:]} {
		part := entry
		part.Changes = half
		parts, err := partsOf(part, limit)
		if err != nil {
			return nil, err
		}
		out = append(out, parts...)
	}
	return out, nil
}
