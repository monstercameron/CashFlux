// SPDX-License-Identifier: MIT

package syncengine

import (
	"encoding/json"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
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
