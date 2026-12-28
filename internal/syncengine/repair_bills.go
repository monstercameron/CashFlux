// SPDX-License-Identifier: MIT

package syncengine

import (
	"encoding/json"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/store"
)

func changesTouchBillDebts(changes []store.RecordChange) bool {
	return slices.ContainsFunc(changes, func(c store.RecordChange) bool {
		return c.Table == recurringTable || c.Table == accountTable && c.After == nil
	})
}

// repairBillDebts takes a debt that is gone off the bills that pay it, as accounts.remove does: one device
// deleted the loan while another one linked a bill to it. The bill itself stays. It is not a reason to
// keep the loan, for nothing was ever booked with it alone.
func repairBillDebts(ds *store.Dataset) ([]store.RecordChange, error) {
	var out []store.RecordChange
	for i, bill := range ds.Recurring {
		if bill.PaysAccountID == "" {
			continue
		}
		if _, there := domain.AccountByID(ds.Accounts, bill.PaysAccountID); there {
			continue
		}
		before, err := json.Marshal(bill)
		if err != nil {
			return nil, err
		}
		bill.PaysAccountID = ""
		after, err := json.Marshal(bill)
		if err != nil {
			return nil, err
		}
		ds.Recurring[i] = bill
		out = append(out, store.RecordChange{Table: recurringTable, ID: bill.ID, Before: before, After: after})
	}
	if len(out) == 0 {
		return nil, nil
	}
	touched := recordTimes(ds.AuditEntries)
	return addRepairEntries(ds, sortedChanges(out), func(k RecordKey) time.Time { return touched[k] })
}

// forgetMatches takes the matches that gave way (see worked_out.go) out of the commands that had made them. Both
// devices found a payment for one due date, and one match stays. Two entries that each made it would say that
// neither can be undone, for nobody knows what comes back. On one device the second command would not have made a
// match at all, and that is what its entry says now. An undo of it forgets the match as well, and an entry that
// did nothing else goes. commands are those that only one side knew.
func forgetMatches(ds *store.Dataset, commands ...[]auditlog.Entry) ([]store.RecordChange, error) {
	made := map[string][]auditlog.RecordChange{} // by entry
	for _, entries := range commands {
		for _, e := range entries {
			byApp := workedOutChanges(e)
			for _, c := range e.Changes {
				if k := (RecordKey{Table: c.Table, ID: c.ID}); byApp[k] != 0 && isBillMatch(k) {
					made[e.ID] = append(made[e.ID], c)
				}
			}
		}
	}
	if len(made) == 0 {
		return nil, nil
	}
	now := map[string]string{}
	for _, link := range ds.TxnLinks {
		if k := (RecordKey{Table: linkTable, ID: link.ID}); isBillMatch(k) {
			raw, err := json.Marshal(link)
			if err != nil {
				return nil, err
			}
			for _, c := range kernel.Describe([]kernel.Change{{Table: k.Table, ID: k.ID, After: raw}}) {
				now[k.ID] = c.After
			}
		}
	}
	forgotten := map[string][]string{} // the matches by entry
	for id, matches := range made {
		for _, c := range matches {
			if is, there := now[c.ID]; !there || is == c.After {
				continue
			}
			with, wentOn := []string{id}, false
			for _, e := range ds.AuditEntries {
				for _, later := range e.Changes {
					if later.Table != c.Table || later.ID != c.ID || later.Before != c.After {
						continue
					}
					with = append(with, e.ID)
					wentOn = wentOn || !later.Removed() || !slices.Contains(e.Undoes, id)
				}
			}
			if wentOn {
				continue
			}
			for _, entry := range with {
				forgotten[entry] = append(forgotten[entry], c.ID)
			}
		}
	}
	var out []store.RecordChange
	kept := ds.AuditEntries[:0:0]
	for _, e := range ds.AuditEntries {
		matches := forgotten[e.ID]
		if matches == nil {
			kept = append(kept, e)
			continue
		}
		next := e
		next.Changes = slices.DeleteFunc(slices.Clone(e.Changes), func(c auditlog.RecordChange) bool {
			return c.Table == linkTable && slices.Contains(matches, c.ID)
		})
		var after any
		if len(next.Changes) > 0 {
			kept, after = append(kept, next), next
		}
		change, err := changeOf(auditLogTable, e.ID, e, after)
		if err != nil {
			return nil, err
		}
		out = append(out, change)
	}
	ds.AuditEntries = kept
	return sortedChanges(out), nil
}
