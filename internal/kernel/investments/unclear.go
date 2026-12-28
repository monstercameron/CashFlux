// SPDX-License-Identifier: MIT

package investments

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// unclear returns the accounts with holdings or sales that do not say in which currency they are. When some
// were entered while the household counted in another currency than for the others, those whose currency comes
// later in the alphabet are asked about once the first are answered.
func (b *books) unclear(accounts []domain.Account) []Unclear {
	var out []Unclear
	for _, account := range accounts {
		groups := map[string]*Unclear{}
		add := func(entered string) *Unclear {
			entered = cmp.Or(entered, b.rates.First())
			if groups[entered] == nil {
				groups[entered] = &Unclear{AccountID: account.ID, Account: account.Name, Entered: entered, Currency: account.Currency}
			}
			return groups[entered]
		}
		for _, h := range b.heldIn([]domain.Account{account}) {
			if h.unclear {
				group := add(h.Entered)
				group.HoldingIDs = append(group.HoldingIDs, h.ID)
			}
		}
		for _, sale := range b.sales {
			if _, known := b.currencyOf(sale); !known && sale.AccountID == account.ID {
				group := add(sale.Entered)
				group.SaleIDs = append(group.SaleIDs, sale.ID)
			}
		}
		if len(groups) > 0 {
			out = append(out, *groups[slices.Min(slices.Collect(maps.Keys(groups)))])
		}
	}
	return out
}

// setCurrency writes the answer of a person into the records it was asked about, and changes nothing
// else in them.
func (p plan) setCurrency(accountID, code string) error {
	account, ok := p.account(accountID)
	if !ok {
		return notFound(kernel.Accounts, accountID)
	}
	if !currency.Valid(code) {
		return problem("currency", ProblemUnknown)
	}
	code = strings.ToUpper(strings.TrimSpace(code))
	for _, found := range p.unclear([]domain.Account{account}) {
		// The older forms saved what was typed in cents of the currency that the household counted in then.
		// 100.00 is 10000 of them, which would be read as 10,000 yen.
		if p.rates.TwoDecimals.Decimals(code) != p.rates.TwoDecimals.Decimals(found.Entered) {
			return problem("currency", ProblemDecimals, found.Entered)
		}
		for _, id := range found.HoldingIDs {
			holding, err := kernel.Require(p.tx, kernel.Holdings, id)
			if err != nil {
				return err
			}
			holding.Currency, holding.Entered = code, ""
			if err := kernel.Put(p.tx, kernel.Holdings, holding); err != nil {
				return err
			}
		}
		for _, id := range found.SaleIDs {
			sale, err := kernel.Require(p.tx, kernel.RealizedSales, id)
			if err != nil {
				return err
			}
			sale.Currency, sale.Entered = code, ""
			if sale.Closed != nil {
				closed := *sale.Closed
				closed.Currency, closed.Entered = cmp.Or(closed.Currency, code), ""
				sale.Closed = &closed
			}
			if err := kernel.Put(p.tx, kernel.RealizedSales, sale); err != nil {
				return err
			}
		}
	}
	return nil
}
