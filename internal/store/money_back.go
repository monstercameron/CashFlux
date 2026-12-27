// SPDX-License-Identifier: MIT

package store

import (
	"maps"
	"slices"

	"github.com/monstercameron/CashFlux/internal/moneyback"
)

// MendMoneyBack takes income categories off money back, see package moneyback. Like mendBudgetStarts it is
// part of every way into the app: opening the household, a restored copy, and a copy from another device.
// Commands do the same in a reaction of the kernel. It returns the ids of the payments it changed and leaves
// the slices and maps of ds alone. A value that cannot be read counts as nothing remembered.
func MendMoneyBack(ds Dataset) (Dataset, []string) {
	var changed []string
	var kinds moneyback.Kinds
	for i, t := range ds.Transactions {
		if !t.IsMoneyBack() {
			continue
		}
		if kinds == nil {
			kinds = moneyback.KindsOf(ds.Categories)
		}
		raw := ds.KV[moneyback.Key(t.ID)]
		was, err := moneyback.Read(raw)
		if err != nil {
			was = moneyback.Aside{}
		}
		next, aside := moneyback.Mend(t, was, kinds)
		if moneyback.Same(t, next) {
			continue
		}
		if len(changed) == 0 {
			ds.Transactions, ds.KV = slices.Clone(ds.Transactions), maps.Clone(ds.KV)
			if ds.KV == nil {
				ds.KV = make(map[string]string)
			}
		}
		ds.Transactions[i] = next
		if text := aside.String(); text != "" {
			ds.KV[moneyback.Key(t.ID)] = text
		} else {
			delete(ds.KV, moneyback.Key(t.ID))
		}
		changed = append(changed, t.ID)
	}
	return ds, changed
}
