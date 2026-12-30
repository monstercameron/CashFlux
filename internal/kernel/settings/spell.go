// SPDX-License-Identifier: MIT

package settings

import (
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/mainmoney"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// spell writes the currency down that held until now in every record of an older version that does not name
// one, before the household counts in another. household are the settings from before. See package mainmoney.
func spell(tx *kernel.Tx, household settings.Settings) error {
	base := household.RatesIn(household.BaseCurrency).First()
	accounts, err := kernel.List(tx, kernel.Accounts)
	if err != nil {
		return err
	}
	old := mainmoney.OldIn(household.RatesIn(household.BaseCurrency), household.Unreadable(), accounts)
	in := make(map[string]string, len(accounts))
	bare := make(map[string]string) // those that did not name their currency
	for _, a := range accounts {
		a, changed := mainmoney.Account(a, base)
		if in[a.ID] = a.Currency; changed {
			bare[a.ID] = a.Currency
		}
	}
	if len(bare) > 0 {
		if err := spellEach(tx, kernel.Transactions, func(t domain.Transaction) (domain.Transaction, bool) {
			return mainmoney.Entry(t, bare[t.AccountID])
		})(); err != nil {
			return err
		}
	}
	for _, write := range []func() error{
		spellEach(tx, kernel.Accounts, func(a domain.Account) (domain.Account, bool) { return mainmoney.Account(a, base) }),
		spellEach(tx, kernel.Holdings, func(h domain.Holding) (domain.Holding, bool) { return mainmoney.Holding(h, in[h.AccountID], base) }),
		spellEach(tx, kernel.RealizedSales, func(s domain.RealizedSale) (domain.RealizedSale, bool) {
			return mainmoney.Sale(s, in[s.AccountID], base)
		}),
		spellEach(tx, kernel.Budgets, old.Budget),
		spellEach(tx, kernel.Recurring, old.Bill),
		spellEach(tx, kernel.Earmarks, old.Earmark),
	} {
		if err := write(); err != nil {
			return err
		}
	}
	raw, ok, err := kernel.Value(tx, kernel.Values, mainmoney.TemplatesKey)
	if err != nil || !ok {
		return err
	}
	text, err := old.Templates(raw)
	if err != nil || text == raw {
		return err
	}
	return kernel.SetValue(tx, kernel.Values, mainmoney.TemplatesKey, text)
}

func spellEach[T any](tx *kernel.Tx, all kernel.Collection[T], named func(T) (T, bool)) func() error {
	return func() error {
		records, err := kernel.List(tx, all)
		if err != nil {
			return err
		}
		for _, record := range records {
			if record, changed := named(record); changed {
				if err := kernel.Put(tx, all, record); err != nil {
					return err
				}
			}
		}
		return nil
	}
}
