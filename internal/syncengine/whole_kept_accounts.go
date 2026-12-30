// SPDX-License-Identifier: MIT

package syncengine

import (
	"encoding/json"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/store"
)

// One device removes an account that the other one still used, so the account stays, see forcedAccounts. The
// command that removed it goes. It had touched whatever names the account, from a goal to the settings of
// the household, and it must not take along what people did to these records.

// removals are the commands that go because the account that they removed stays, by the entry, on each device.
type removals struct{ local, server map[string]bool }

func removalsOfKept(forced map[RecordKey]MergePreference, localInfo, serverInfo divergedInfo) removals {
	return removals{accountDeletions(localInfo.coupled, forced, PreferServer), accountDeletions(serverInfo.coupled, forced, PreferLocal)}
}

// accountDeletions returns the commands that deleted an account which stays because of the other
// device, and the undos of these commands.
func accountDeletions(entries []auditlog.Entry, forced map[RecordKey]MergePreference, keepSide MergePreference) map[string]bool {
	gone := map[string]bool{}
	deletes := func(e auditlog.Entry) bool {
		return slices.ContainsFunc(e.Undoes, func(id string) bool { return gone[id] }) ||
			slices.ContainsFunc(e.Changes, func(c auditlog.RecordChange) bool {
				side, ok := forced[RecordKey{Table: accountTable, ID: c.ID}]
				return c.Table == accountTable && c.Removed() && ok && side == keepSide
			})
	}
	for found := true; found; {
		found = false
		for _, e := range entries {
			if !gone[e.ID] && deletes(e) {
				gone[e.ID], found = true, true
			}
		}
	}
	return gone
}

// without is info without the commands that go, and the records that nobody else on that device touched. Such a
// command ties no records together, and what it changed is no change that anybody has to choose about.
func (info divergedInfo) without(gone map[string]bool) (divergedInfo, map[RecordKey]bool) {
	if len(gone) == 0 {
		return info, nil
	}
	all := info.coupledKeys
	rebuildCoupledEntries(&info, slices.DeleteFunc(slices.Clone(info.coupled), func(e auditlog.Entry) bool { return gone[e.ID] }))
	alone := map[RecordKey]bool{}
	for k := range all {
		if !info.coupledKeys[k] && !info.descKeys[k] {
			alone[k] = true
		}
	}
	return info, alone
}

// releaseTakenAway takes the payments out of forced that a person moved or removed before deleting
// their account, which the app asks for. The account stays for the payments of the other device, but
// these go where their own command says, or they would come back while Activity has them as removed.
func releaseTakenAway(forced map[RecordKey]MergePreference, localInfo, serverInfo divergedInfo, gone removals) {
	release := func(entries []auditlog.Entry, gone map[string]bool, keepSide MergePreference) {
		if len(gone) == 0 {
			return
		}
		for _, e := range entries {
			if gone[e.ID] {
				continue
			}
			for _, c := range e.Changes {
				if k := (RecordKey{Table: c.Table, ID: c.ID}); c.Table == transactionTable && forced[k] == keepSide {
					delete(forced, k)
				}
			}
		}
	}
	release(localInfo.coupled, gone.local, PreferServer)
	release(serverInfo.coupled, gone.server, PreferLocal)
}

// keptWork is what stays of the records that people changed on the device that removed an account.
type keptWork struct {
	// back are the records that went with the account, as they were.
	back map[RecordKey]json.RawMessage
	// detached are the steps that made a record name the account no more.
	detached []detached
}

type detached struct {
	change auditlog.RecordChange
	at     time.Time
}

// note writes these steps into the history. Each stands where the removal stood, so that Undo still finds
// every step of the record.
func (w keptWork) note(ds *store.Dataset) {
	ds.AuditEntries = slices.Clone(ds.AuditEntries)
	for _, d := range w.detached {
		ds.AuditEntries = append(ds.AuditEntries, repairEntry(d.change, timesRepaired(ds.AuditEntries, d.change), d.at))
	}
}

// dropForcedAccountDeletions marks the commands that go with the side that keeps the account, so that they
// leave Activity and are named as dropped. An undo of the removal goes with it, because Activity cannot undo
// what is not in it. What only the removal touched, such as the earlier balances of the account, comes from
// the side that keeps it. What people did to a record on the device with the removal stays.
func dropForcedAccountDeletions(choice, forced map[RecordKey]MergePreference, localInfo, serverInfo divergedInfo) keptWork {
	known, work := knownRecordTables(), keptWork{back: map[RecordKey]json.RawMessage{}}
	dropOn := func(entries []auditlog.Entry, gone map[string]bool, keepSide MergePreference) {
		if len(gone) == 0 {
			return
		}
		entries = slices.Clone(entries)
		auditlog.Sort(entries)
		slices.Reverse(entries) // the oldest first
		changed, last := map[RecordKey]bool{}, map[RecordKey]string{}
		for _, e := range entries {
			stays := !gone[e.ID] && choice[RecordKey{Table: auditLogTable, ID: e.ID}] != keepSide
			for _, c := range e.Changes {
				k := RecordKey{Table: c.Table, ID: c.ID}
				changed[k] = changed[k] || stays
				if stays || gone[e.ID] {
					last[k] = e.ID
				}
			}
		}
		for _, e := range entries {
			if !gone[e.ID] {
				continue
			}
			choice[RecordKey{Table: auditLogTable, ID: e.ID}] = keepSide
			for _, c := range e.Changes {
				k := RecordKey{Table: c.Table, ID: c.ID}
				switch {
				case !known[c.Table] || isSavedListKey(c.Table, c.ID):
				case !changed[k] || c.Removed() && last[k] == e.ID && c.Record == nil:
					choice[k] = keepSide
				case c.Removed() && last[k] == e.ID:
					work.back[k] = c.Record
				default:
					work.detach(e, c)
				}
			}
		}
	}
	gone := removalsOfKept(forced, localInfo, serverInfo)
	dropOn(localInfo.coupled, gone.local, PreferServer)
	dropOn(serverInfo.coupled, gone.server, PreferLocal)
	return work
}

// detach notes one step of a record that a command took which goes. A removal and its undo leave nothing.
func (w *keptWork) detach(e auditlog.Entry, c auditlog.RecordChange) {
	for i, noted := range slices.Backward(w.detached) {
		before := noted.change
		if before.Table != c.Table || before.ID != c.ID {
			continue
		}
		if before.Before == c.After && before.After == c.Before {
			w.detached = slices.Delete(w.detached, i, i+1)
			return
		}
		break
	}
	w.detached = append(w.detached, detached{c, e.At})
}

// putBack adds the records that went with an account which stays to the changes of a merge.
func putBack(changes []store.RecordChange, back map[RecordKey]json.RawMessage) []store.RecordChange {
	for _, k := range sortedKeys(back) {
		changes = slices.DeleteFunc(changes, func(c store.RecordChange) bool { return c.Table == k.Table && c.ID == k.ID })
		changes = append(changes, store.RecordChange{Table: k.Table, ID: k.ID, After: back[k]})
	}
	return changes
}
