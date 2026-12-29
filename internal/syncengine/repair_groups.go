// SPDX-License-Identifier: MIT

package syncengine

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/store"
)

// repairGroups leaves an account that two sides put into different groups in one of them, the same on every device.
func repairGroups(ds *store.Dataset) ([]store.RecordChange, error) {
	in := map[string]bool{}
	twice := false
	for _, group := range ds.AccountGroups {
		for _, id := range group.AccountIDs {
			twice = twice || in[id]
			in[id] = true
		}
	}
	if !twice {
		return nil, nil
	}
	repaired, changes, err := inKernel(*ds, accounts.KeepOneGroup)
	if err != nil || len(changes) == 0 {
		return nil, err
	}
	ds.AccountGroups = repaired.AccountGroups
	touched := recordTimes(ds.AuditEntries)
	return addRepairEntries(ds, sortedChanges(changes), func(k RecordKey) time.Time { return touched[k] })
}
