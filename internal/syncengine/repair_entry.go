// SPDX-License-Identifier: MIT

package syncengine

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/store"
)

const (
	// joinCommand is the history entry for lists of two devices that were put together.
	joinCommand = "sync.join"
	// repairCommand is the history entry for a record that only fits together again because the app
	// changed it after a sync: the interest of a loan payment, or a category that is gone.
	repairCommand = "sync.repair"

	joinPrefix   = "sync-join-"
	repairPrefix = "sync-fix-"
)

// IsUpkeep reports whether a history entry was written by sync itself and not for something that a
// person or the app's own work did. Upkeep is never counted or named as kept or dropped.
func IsUpkeep(command string) bool { return command == joinCommand || command == repairCommand }

// recordTimes is when the history last says that something touched each record.
func recordTimes(entries []auditlog.Entry) map[RecordKey]time.Time {
	out := make(map[RecordKey]time.Time)
	for _, e := range entries {
		for _, c := range e.Changes {
			if k := (RecordKey{Table: c.Table, ID: c.ID}); e.At.After(out[k]) {
				out[k] = e.At
			}
		}
	}
	return out
}

// addRepairEntries writes one history entry for each repaired record into ds and returns the changes
// with those entries. Entries of single records keep unrelated records apart when two devices are put
// together later, and undoing the change that made a repair necessary takes the repair along. An entry depends only on the change, how often the history has it already, and since,
// so that devices that repair the same thing by themselves write the same entry.
func addRepairEntries(ds *store.Dataset, changes []store.RecordChange, since func(RecordKey) time.Time) ([]store.RecordChange, error) {
	return addRepairs(ds, changes, since, false)
}

// addRepairs is addRepairEntries, and workedOut says that every command works these records out again, see
// auditlog.RecordChange.
func addRepairs(ds *store.Dataset, changes []store.RecordChange, since func(RecordKey) time.Time, workedOut bool) ([]store.RecordChange, error) {
	out := slices.Clone(changes)
	for _, change := range changes {
		described := kernel.Describe([]kernel.Change{{Table: change.Table, ID: change.ID, Before: change.Before, After: change.After}})
		if len(described) == 0 {
			continue
		}
		described[0].WorkedOut = workedOut
		c := described[0]
		at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		if last := since(RecordKey{Table: c.Table, ID: c.ID}); !last.IsZero() {
			at = last.UTC().Add(time.Millisecond) // right after what made it necessary
		}
		entry := repairEntry(c, timesRepaired(ds.AuditEntries, c), at)
		raw, err := json.Marshal(entry)
		if err != nil {
			return nil, fmt.Errorf("syncengine: marshal the history entry of a repair: %w", err)
		}
		ds.AuditEntries = append(ds.AuditEntries, entry)
		out = append(out, store.RecordChange{Table: auditLogTable, ID: entry.ID, After: raw})
	}
	return out, nil
}

// repairEntry is the history entry of one repaired record. before is how often the history has it already.
func repairEntry(c auditlog.RecordChange, before int, at time.Time) auditlog.Entry {
	action := "updated"
	switch {
	case c.Added():
		action = "added"
	case c.Removed():
		action = "deleted"
	}
	return auditlog.Entry{
		ID: repairID(c, before), At: at, Actor: "system", Action: action,
		EntityType: c.Table, EntityID: c.ID, Summary: c.Name,
		Command: repairCommand, Needs: "app", Changes: auditlog.Changes{c},
	}
}

func sameTransition(a, b auditlog.RecordChange) bool {
	return a.Table == b.Table && a.ID == b.ID && a.Before == b.Before && a.After == b.After
}

func timesRepaired(entries []auditlog.Entry, c auditlog.RecordChange) int {
	n := 0
	for _, e := range entries {
		if e.Command == repairCommand && slices.ContainsFunc(e.Changes, func(o auditlog.RecordChange) bool { return sameTransition(o, c) }) {
			n++
		}
	}
	return n
}

func repairID(c auditlog.RecordChange, before int) string {
	h := sha256.New()
	for _, part := range []string{c.Table, c.ID, c.Before, c.After, strconv.Itoa(before)} {
		h.Write([]byte(part))
		h.Write([]byte{0})
	}
	return repairPrefix + hex.EncodeToString(h.Sum(nil)[:9])
}

// sortedChanges orders changes by record, so that every device writes them in the same order.
func sortedChanges(changes []store.RecordChange) []store.RecordChange {
	slices.SortStableFunc(changes, func(a, b store.RecordChange) int {
		return cmp.Or(cmp.Compare(a.Table, b.Table), cmp.Compare(a.ID, b.ID))
	})
	return changes
}

// repairedKeys returns the records, and their entries, that only a repair changed on one side, or that a command
// only left to the app.
func repairedKeys(info divergedInfo) map[RecordKey]bool {
	out := make(map[RecordKey]bool, 2*len(info.repairs))
	for _, e := range info.repairs {
		out[RecordKey{Table: auditLogTable, ID: e.ID}] = true
		for _, c := range e.Changes {
			if k := (RecordKey{Table: c.Table, ID: c.ID}); !info.coupledKeys[k] && !info.descKeys[k] {
				out[k] = true
			}
		}
	}
	for _, keys := range info.workedOut {
		for k := range keys {
			if !info.coupledKeys[k] && !info.descKeys[k] {
				out[k] = true
			}
		}
	}
	return out
}

// repairsDroppedElsewhere returns the repairs in this device's history that are neither waiting nor on
// the server. They come back with their record when a merge brings that back, see droppedElsewhere.
func repairsDroppedElsewhere(all, waiting, server []auditlog.Entry, hasPending bool, refTime time.Time) []auditlog.Entry {
	if !hasPending {
		return nil
	}
	var out []auditlog.Entry
	for _, e := range all {
		if e.Command == repairCommand && !e.Whole {
			out = append(out, e)
		}
	}
	if len(out) == 0 {
		return nil
	}
	have := make(map[string]bool, len(waiting)+len(server))
	for _, list := range [2][]auditlog.Entry{waiting, server} {
		for _, e := range list {
			have[e.ID] = true
		}
	}
	age := newAgeFilter(all, server, refTime)
	return slices.DeleteFunc(out, func(e auditlog.Entry) bool { return have[e.ID] || age.cleared(e) })
}

// keepRepairsWithRecords gives every repair the side that its record comes from.
func keepRepairsWithRecords(choice map[RecordKey]MergePreference, repairs ...[]auditlog.Entry) {
	for _, list := range repairs {
		for _, e := range list {
			for _, c := range e.Changes {
				if side, decided := choice[RecordKey{Table: c.Table, ID: c.ID}]; decided {
					choice[RecordKey{Table: auditLogTable, ID: e.ID}] = side
				}
			}
		}
	}
}
