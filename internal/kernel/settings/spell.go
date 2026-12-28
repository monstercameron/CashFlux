// SPDX-License-Identifier: MIT

package settings

import (
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/mainmoney"
)

// spell writes the currency down that held until now in every record of an older version that does not name
// one, before the household counts in another. base is the main currency that they were entered under. See
// package mainmoney.
func spell(tx *kernel.Tx, base string) error {
	accounts, err := kernel.List(tx, kernel.Accounts)
	if err != nil {
		return err
	}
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
		spellEach(tx, kernel.Budgets, func(b domain.Budget) (domain.Budget, bool) { return mainmoney.Budget(b, base) }),
		spellEach(tx, kernel.Recurring, func(r domain.Recurring) (domain.Recurring, bool) { return mainmoney.Bill(r, base) }),
		spellEach(tx, kernel.Earmarks, func(e domain.Earmark) (domain.Earmark, bool) { return mainmoney.Earmark(e, base) }),
	} {
		if err := write(); err != nil {
			return err
		}
	}
	raw, ok, err := kernel.Value(tx, kernel.Values, mainmoney.TemplatesKey)
	if err != nil || !ok {
		return err
	}
	text, changed, err := mainmoney.Templates(raw, base, func(id string) string { return in[id] })
	if err != nil || !changed {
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
