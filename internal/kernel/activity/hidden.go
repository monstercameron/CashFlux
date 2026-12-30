// SPDX-License-Identifier: MIT

package activity

import (
	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// hiddenBy is the part that says since when a record is removed, for the kinds that stay in the books because months that
// are over still count them. For people such a record is gone.
var hiddenBy = map[string]string{kernel.Recurring.Table(): "removedOn", kernel.Budgets.Table(): "endedOn"}

// hides reports whether a change removed such a record, or brought it back.
func hides(change auditlog.RecordChange) (went, came bool) {
	for _, field := range change.Fields {
		if field.Key != "" && field.Key == hiddenBy[change.Table] {
			return field.Before == nil, field.After == nil
		}
	}
	return false, false
}

// hidden reports whether what a record is at some moment is removed.
func hidden(table string, of contents) bool {
	name := hiddenBy[table]
	if name == "" || of == nil {
		return false
	}
	part, _ := of(name)
	return part != nil
}
