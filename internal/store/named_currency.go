// SPDX-License-Identifier: MIT

package store

import (
	"maps"
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/mainmoney"
)

// nameCurrencies gives the amounts that older versions kept without a currency the one they were read in, once on
// ingress, and notes where nothing says that it is right. Holdings and sales are not counted before somebody says
// their currency, so they stay as they are. Explicit currencies and the caller's dataset are preserved.
func nameCurrencies(ds Dataset) Dataset {
	old := oldAmounts(ds.Settings, ds.Accounts)
	ds.Budgets = eachNamed(ds.Budgets, old.Budget)
	ds.Recurring = eachNamed(ds.Recurring, old.Bill)
	ds.Earmarks = eachNamed(ds.Earmarks, old.Earmark)
	ds.Transactions = eachNamed(ds.Transactions, old.Entry)
	// Together with its payments: a balance cannot add money of a currency to money of none.
	ds.Accounts = eachNamed(ds.Accounts, old.Account)
	if raw := ds.KV[mainmoney.TemplatesKey]; raw != "" {
		if named, err := old.Templates(raw); err == nil && named != raw {
			ds.KV = maps.Clone(ds.KV)
			ds.KV[mainmoney.TemplatesKey] = named
		}
	}
	return ds
}

func oldAmounts(s Settings, accounts []domain.Account) mainmoney.Old {
	return mainmoney.OldIn(s.RatesIn(s.BaseCurrency), slices.Collect(maps.Keys(s.UnreadRates)), accounts)
}

// eachNamed returns the same slice when every record names its currency.
func eachNamed[T any](records []T, name func(T) (T, bool)) []T {
	copied := false
	for i := range records {
		if named, changed := name(records[i]); changed {
			if !copied {
				records, copied = slices.Clone(records), true
			}
			records[i] = named
		}
	}
	return records
}
