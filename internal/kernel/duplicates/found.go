// SPDX-License-Identifier: MIT

package duplicates

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/dedupe"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
)

// copiesDeps are the tables that decide which entries may be there more than once.
var copiesDeps = []string{
	kernel.Transactions.Table(), kernel.Accounts.Table(), kernel.TxnLinks.Table(), kernel.Recurring.Table(),
	kernel.PayeeAliases.Table(), kernel.SettingsTable, kernel.Values.Table(),
}

// copiesOf returns the entries of the household that may be there more than once. The page asks for all of
// them and then for each group it shows, so they are kept until something they depend on changes.
func copiesOf(r kernel.Reader) ([]dedupe.Copies, error) {
	return kernel.Cached(r, "duplicates.copies", "", copiesDeps, cloneCopies, func() ([]dedupe.Copies, error) { return kernelread.Copies(r) })
}

func cloneCopies(in []dedupe.Copies) []dedupe.Copies {
	out := slices.Clone(in)
	for i := range out {
		out[i].Names, out[i].Entries = slices.Clone(out[i].Names), slices.Clone(out[i].Entries)
		for j, e := range out[i].Entries {
			if e.To != nil {
				to := *e.To
				out[i].Entries[j].To = &to
			}
		}
	}
	return out
}
