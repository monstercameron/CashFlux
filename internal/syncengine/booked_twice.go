// SPDX-License-Identifier: MIT

package syncengine

import (
	"encoding/json"
	"slices"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/store"
)

// Two devices can each import a file of one format, and the files share some days. The id of a payment follows
// from its line, so both book the same payment, and the two differ only in the import that they name. Nobody has
// to choose between these, and no import goes with them: a booked payment gives way like what the app works out
// by itself, see worked_out.go. It then belongs to the import that was there first, and to the other one when
// that is taken back. What somebody changed about it after the import stays.

// importCommand books the lines of a file.
const importCommand = "documents.add"

// bookedBy returns the payments that imports of a side added and that are still there, each as its line was
// booked, without the import. The entries of both sides in shared are left out. last returns what a payment is now.
func bookedBy(entries []auditlog.Entry, shared map[string]bool, last func(id string) (json.RawMessage, error)) map[RecordKey]string {
	added, changed := map[RecordKey]auditlog.Entry{}, map[RecordKey][]auditlog.Entry{}
	for _, e := range entries {
		if e.Command != importCommand || shared[e.ID] || len(e.Undoes) > 0 {
			continue
		}
		for _, c := range e.Changes {
			if c.Table == transactionTable && c.Added() {
				added[RecordKey{Table: c.Table, ID: c.ID}] = e
			}
		}
	}
	if len(added) == 0 {
		return nil
	}
	for _, e := range entries {
		for _, c := range e.Changes {
			k := RecordKey{Table: c.Table, ID: c.ID}
			if first, ok := added[k]; ok && first.ID != e.ID && e.Later(first) {
				changed[k] = append(changed[k], e)
			}
		}
	}
	out := map[RecordKey]string{}
	for k := range added {
		raw, err := last(k.ID)
		if err != nil || raw == nil {
			continue
		}
		later := changed[k]
		auditlog.Sort(later) // newest first
		for _, e := range later {
			at := slices.IndexFunc(e.Changes, func(c auditlog.RecordChange) bool { return c.Table == k.Table && c.ID == k.ID })
			if raw, err = beforeChange(e.Changes[at], raw, e.Dropped); err != nil || raw == nil {
				break
			}
		}
		var t domain.Transaction
		if err != nil || raw == nil || json.Unmarshal(raw, &t) != nil {
			continue
		}
		t.SourceDocID = ""
		if raw, err = json.Marshal(t); err == nil {
			out[k] = string(raw)
		}
	}
	return out
}

// bookedByBoth returns the payments that an import of each side booked from the same line and in the same way.
func bookedByBoth(mine, theirs []auditlog.Entry, here, there func(id string) (json.RawMessage, error)) map[RecordKey]bool {
	shared, own := map[string]bool{}, map[string]bool{}
	for _, e := range mine {
		own[e.ID] = true
	}
	for _, e := range theirs {
		shared[e.ID] = own[e.ID]
	}
	left := bookedBy(mine, shared, here)
	if len(left) == 0 {
		return nil
	}
	right, out := bookedBy(theirs, shared, there), map[RecordKey]bool{}
	for k, was := range left {
		if is, both := right[k]; both && is == was {
			out[k] = true
		}
	}
	return out
}

// madeByBoth returns the payments that both sides booked, from a file or because a bill was due.
func madeByBoth(mine, theirs []auditlog.Entry, here, there func(id string) (json.RawMessage, error)) bothSides {
	var out bothSides
	for k := range bookedByBoth(mine, theirs, here, there) {
		out.add(k, true, true)
	}
	out.addPostings(onlyIn(mine, theirs), onlyIn(theirs, mine))
	return out
}

// bookedInChanges is madeByBoth for changes that meet.
func bookedInChanges(local, remote []store.RecordChange) bothSides {
	here, there := lastChanges(local), lastChanges(remote)
	mine, _ := parseAddedAudits(here)
	theirs, _ := parseAddedAudits(there)
	last := func(of map[RecordKey]store.RecordChange) func(string) (json.RawMessage, error) {
		return func(id string) (json.RawMessage, error) {
			return of[RecordKey{Table: transactionTable, ID: id}].After, nil
		}
	}
	return madeByBoth(mine, theirs, last(here), last(there))
}

// bookedInDatasets is madeByBoth for two whole households.
func bookedInDatasets(local, server store.Dataset) bothSides {
	last := func(ds store.Dataset) func(string) (json.RawMessage, error) {
		var at map[string]int
		return func(id string) (json.RawMessage, error) {
			if at == nil {
				at = make(map[string]int, len(ds.Transactions))
				for i, t := range ds.Transactions {
					at[t.ID] = i
				}
			}
			if i, ok := at[id]; ok {
				return json.Marshal(ds.Transactions[i])
			}
			return nil, nil
		}
	}
	return madeByBoth(local.AuditEntries, server.AuditEntries, last(local), last(server))
}

// givesWay is workedOutChanges with what both sides booked and gives way on the side of the entry.
func givesWay(e auditlog.Entry, booked map[RecordKey]bool) map[RecordKey]workedOut {
	out := workedOutChanges(e)
	posts := postsBills(e)
	if e.Command != importCommand && !posts || len(e.Undoes) > 0 || len(booked) == 0 {
		return out
	}
	for _, c := range e.Changes {
		if k := (RecordKey{Table: c.Table, ID: c.ID}); booked[k] && (c.Added() || posts && c.Table == recurringTable) {
			if out == nil {
				out = map[RecordKey]workedOut{}
			}
			out[k] = followed
		}
	}
	return out
}
