// SPDX-License-Identifier: MIT

package websync

import (
	"cmp"
	"slices"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/store"
)

// importCommand books the lines of a file.
const importCommand = "documents.add"

// droppedPayments names the payments that go with an import, oldest first: those that it had booked and that a side
// without this import does not have. The name of the file alone does not say what is gone. A transfer is told once,
// by the side that pays.
func droppedPayments(e auditlog.Entry, datasets ...store.Dataset) []settings.DroppedChange {
	if e.Command != importCommand || len(e.Undoes) > 0 {
		return nil
	}
	added := map[string]bool{}
	for _, c := range e.Changes {
		if c.Table == "transactions" && c.Added() {
			added[c.ID] = true
		}
	}
	var gone []domain.Transaction
	stays, without := map[string]bool{}, false
	for _, ds := range datasets {
		has := slices.ContainsFunc(ds.AuditEntries, func(other auditlog.Entry) bool { return other.ID == e.ID })
		without = without || !has
		for _, t := range ds.Transactions {
			switch {
			case !added[t.ID]:
			case has:
				gone = append(gone, t)
			default:
				stays[t.ID] = true
			}
		}
	}
	if !without {
		return nil // both sides have the import, so nothing says what goes with it
	}
	paying := map[string]bool{}
	for _, t := range gone {
		if t.TransferGroupID != "" && t.Amount.IsNegative() {
			paying[t.TransferGroupID] = true
		}
	}
	gone = slices.DeleteFunc(gone, func(t domain.Transaction) bool {
		return stays[t.ID] || repay.IsShare(t.AccountID, t.ID) || t.Amount.IsPositive() && paying[t.TransferGroupID]
	})
	slices.SortStableFunc(gone, func(a, b domain.Transaction) int {
		return cmp.Or(a.Date.Compare(b.Date), cmp.Compare(a.ID, b.ID))
	})
	out := make([]settings.DroppedChange, 0, len(gone))
	for _, t := range gone {
		out = append(out, settings.DroppedChange{Kind: "payment",
			Name: cmp.Or(t.Payee, t.Desc, lookupRecordName("accounts", t.AccountID, datasets...)), Amount: t.Amount, Day: t.Date})
	}
	return out
}
