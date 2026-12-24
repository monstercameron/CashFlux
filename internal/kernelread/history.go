// SPDX-License-Identifier: MIT

package kernelread

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// WasAdded returns which of these records the history says were added at some time, by whoever and however.
// One that was added and is not there any more was undone or deleted. With an id that follows from what a
// record is for, such as a month, the app tells from this what it must not do again by itself. The history
// goes back twelve months.
func WasAdded(r kernel.Reader, table string, ids ...string) (map[string]bool, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	entries, err := kernel.List(r, kernel.History)
	if err != nil {
		return nil, err
	}
	added := make(map[string]bool)
	for _, entry := range entries {
		for _, change := range entry.Changes {
			if change.Added() && change.Table == table && slices.Contains(ids, change.ID) {
				added[change.ID] = true
			}
		}
	}
	return added, nil
}

// WasSet is WasAdded for the named values in kernel.Values, such as the one that says a due date is booked.
func WasSet(r kernel.Reader, names ...string) (map[string]bool, error) {
	return WasAdded(r, valuesTable, names...)
}

// valuesTable is what the history calls kernel.Values.
const valuesTable = "appkv"
