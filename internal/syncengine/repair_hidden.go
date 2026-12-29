// SPDX-License-Identifier: MIT

package syncengine

import (
	"encoding/json"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/store"
)

// A bill or a budget that months which are over still count stays in the books when somebody removes it, marked as
// removed. For everything that names it, it is gone like any other one. Only the payments of such a bill keep it.

// hiddenIn returns the records of ds that are marked as removed, by their key, each with its name.
func hiddenIn(ds *store.Dataset) map[RecordKey]goneRecord {
	out := map[RecordKey]goneRecord{}
	for i := range ds.Budgets {
		if b := &ds.Budgets[i]; !b.EndedOn.IsZero() {
			key := RecordKey{Table: kernel.Budgets.Table(), ID: b.ID}
			out[key] = goneRecord{key: key, name: b.Name}
		}
	}
	for i := range ds.Recurring {
		if item := &ds.Recurring[i]; !item.RemovedOn.IsZero() {
			key := RecordKey{Table: kernel.Recurring.Table(), ID: item.ID}
			out[key] = goneRecord{key: key, name: item.Label}
		}
	}
	if len(out) == 0 {
		return out
	}
	for _, e := range ds.AuditEntries {
		if e.Whole {
			continue
		}
		for _, c := range e.Changes {
			key := RecordKey{Table: c.Table, ID: c.ID}
			if g, ok := out[key]; ok && e.At.After(g.at) {
				g.at = e.At
				out[key] = g
			}
		}
	}
	return out
}

// forgetBill takes a bill that is gone out of its payments. One that is marked as removed keeps them. So does one that a
// device deleted because nothing had been paid for it, when the other device has paid it: it comes back marked as
// removed, as if that payment had come first.
func forgetBill(tx *kernel.Tx, g goneRecord) error {
	if _, here, err := kernel.Get(tx, kernel.Recurring, g.key.ID); err != nil || here {
		return err
	}
	paid, err := billWasPaid(tx, g.key.ID)
	if err != nil {
		return err
	}
	var item domain.Recurring
	if !paid || g.at.IsZero() || g.record == nil || json.Unmarshal(g.record, &item) != nil {
		return recurring.Forget(tx, map[string]string{g.key.ID: g.name})
	}
	year, month, day := g.at.Date()
	if item, err = kernelread.HiddenBill(tx, item, time.Date(year, month, day, 0, 0, 0, 0, time.UTC)); err != nil {
		return err
	}
	return kernel.Put(tx, kernel.Recurring, item)
}

// billWasPaid reports whether an entry that is there is linked to a bill as its payment.
func billWasPaid(tx *kernel.Tx, id string) (bool, error) {
	links, err := kernel.List(tx, kernel.TxnLinks)
	if err != nil {
		return false, err
	}
	for _, link := range links {
		if link.Kind != domain.TxnLinkBillMatch || link.RecurringID != id {
			continue
		}
		if _, here, err := kernel.Get(tx, kernel.Transactions, link.Primary()); err != nil || here {
			return here, err
		}
	}
	return false, nil
}
