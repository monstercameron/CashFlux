// SPDX-License-Identifier: MIT

package syncengine

import (
	"encoding/json"
	"maps"
	"slices"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/store"
)

// forgetGivenWay takes what gave way out of the commands that had made it, see worked_out.go, booked_twice.go and
// booked_bills.go. Both devices made one record, and one of the two stays. Two entries that each made it would say
// that neither can be undone, for nobody knows what comes back. On one device the second command would not have made
// the record at all, and that is what its entry says now. An undo of it forgets the record as well, and an entry
// that did nothing else goes. own are the commands that
// only this side knew, others those that only the other one did, and unsent those of own that are not on the server.
func forgetGivenWay(ds *store.Dataset, own, others, unsent []auditlog.Entry, theirPaid string) ([]store.RecordChange, error) {
	matches, err := forgetMatches(ds, own, others, entryIDs(unsent))
	if err != nil {
		return nil, err
	}
	postings, err := forgetPostings(ds, unsent, others, theirPaid)
	if err != nil {
		return nil, err
	}
	return append(matches, postings...), nil
}

// forgetMatches does it for the matches, and for what two imports booked or two runs of the app made.
func forgetMatches(ds *store.Dataset, own, others []auditlog.Entry, unsent map[string]bool) ([]store.RecordChange, error) {
	made := map[RecordKey][]making{}
	for _, e := range slices.Concat(own, others) {
		byApp, ofRun := workedOutChanges(e), madeBy(e)
		for _, c := range e.Changes {
			k := RecordKey{Table: c.Table, ID: c.ID}
			booked := k.Table == transactionTable && c.Added() && e.Command == importCommand && len(e.Undoes) == 0
			if booked || byApp[k] != 0 && isBillMatch(k) || slices.Contains(ofRun, k) {
				made[k] = append(made[k], making{e, c.After})
			}
		}
	}
	maps.DeleteFunc(made, func(k RecordKey, all []making) bool { return len(all) < 2 && !isBillMatch(k) })
	if len(made) == 0 {
		return nil, nil
	}
	now, err := contentsOf(ds, made)
	if err != nil {
		return nil, err
	}
	type step struct {
		entry auditlog.Entry
		auditlog.RecordChange
	}
	after := map[RecordKey][]step{} // the changes of these records that began with something
	for _, e := range ds.AuditEntries {
		for _, c := range e.Changes {
			if k := (RecordKey{Table: c.Table, ID: c.ID}); made[k] != nil && !c.Added() {
				after[k] = append(after[k], step{e, c})
			}
		}
	}
	mine, theirs := entryIDs(own), entryIDs(others)
	forgotten := map[string]map[RecordKey]bool{} // by entry
	for k, all := range made {
		stays := theOneThatStays(all, now[k], unsent)
		for _, one := range all {
			if _, there := now[k]; !there || one.by.ID == stays {
				continue
			}
			with, wentOn := []string{one.by.ID}, false
			for _, later := range after[k] {
				apart := mine[one.by.ID] && theirs[later.entry.ID] || theirs[one.by.ID] && mine[later.entry.ID]
				if later.Before == one.after && !apart { // both can have made the very same
					with = append(with, later.entry.ID)
					wentOn = wentOn || !later.Removed() || !slices.Contains(later.entry.Undoes, one.by.ID)
				}
			}
			if wentOn {
				continue
			}
			for _, id := range with {
				if forgotten[id] == nil {
					forgotten[id] = map[RecordKey]bool{}
				}
				forgotten[id][k] = true
			}
		}
	}
	return rewriteEntries(ds, func(e *auditlog.Entry) bool {
		gone := forgotten[e.ID]
		e.Changes = slices.DeleteFunc(slices.Clone(e.Changes), func(c auditlog.RecordChange) bool {
			return gone[RecordKey{Table: c.Table, ID: c.ID}]
		})
		return gone != nil
	})
}

// making is a command that made a record, and what the history says it was then.
type making struct {
	by    auditlog.Entry
	after string
}

// theOneThatStays returns the id of the command whose record is there now. When all of them made the same, it is one that
// the others have already.
func theOneThatStays(all []making, now string, unsent map[string]bool) string {
	var first *auditlog.Entry
	for _, one := range all {
		if one.after != now {
			continue
		}
		if first == nil || unsent[first.ID] && !unsent[one.by.ID] || unsent[first.ID] == unsent[one.by.ID] && first.Later(one.by) {
			first = &one.by
		}
	}
	if first == nil {
		return ""
	}
	return first.ID
}

// rewriteEntries corrects entries of the history with to, which says whether it did. An entry that has no changes
// left goes.
func rewriteEntries(ds *store.Dataset, to func(*auditlog.Entry) bool) ([]store.RecordChange, error) {
	var out []store.RecordChange
	kept := ds.AuditEntries[:0:0]
	for _, e := range ds.AuditEntries {
		next := e
		if !to(&next) {
			kept = append(kept, e)
			continue
		}
		var after any
		if len(next.Changes) > 0 {
			kept, after = append(kept, next), next
		}
		change, err := changeOf(auditLogTable, e.ID, e, after)
		if err != nil {
			return nil, err
		}
		if after == nil {
			change.Before = nil // with it, this would look like a device that trims its history, which is not shared
		}
		out = append(out, change)
	}
	ds.AuditEntries = kept
	return sortedChanges(out), nil
}

// contentsOf returns how the history writes down what these payments and links are now. What is gone is missing.
func contentsOf[T any](ds *store.Dataset, of map[RecordKey]T) (map[RecordKey]string, error) {
	out := map[RecordKey]string{}
	add := func(k RecordKey, record any) error {
		if _, asked := of[k]; !asked {
			return nil
		}
		raw, err := json.Marshal(record)
		if err != nil {
			return err
		}
		for _, c := range kernel.Describe([]kernel.Change{{Table: k.Table, ID: k.ID, After: raw}}) {
			out[k] = c.After
		}
		return nil
	}
	for _, link := range ds.TxnLinks {
		if err := add(RecordKey{Table: linkTable, ID: link.ID}, link); err != nil {
			return nil, err
		}
	}
	for _, t := range ds.Transactions {
		if err := add(RecordKey{Table: transactionTable, ID: t.ID}, t); err != nil {
			return nil, err
		}
	}
	for _, task := range ds.Tasks {
		if err := add(RecordKey{Table: taskTable, ID: task.ID}, task); err != nil {
			return nil, err
		}
	}
	for _, run := range ds.WorkflowRuns {
		if err := add(RecordKey{Table: workflowRunTable, ID: run.ID}, run); err != nil {
			return nil, err
		}
	}
	return out, nil
}
