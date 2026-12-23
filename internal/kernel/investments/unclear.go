// SPDX-License-Identifier: MIT

package investments

import (
	"strings"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// unclear returns the accounts with holdings or sales that do not say in which currency they are.
func (b *books) unclear(accounts []domain.Account) []Unclear {
	var out []Unclear
	for _, account := range accounts {
		found := Unclear{AccountID: account.ID, Account: account.Name, Entered: b.rates.Base, Currency: account.Currency}
		for _, h := range b.heldIn([]domain.Account{account}) {
			if h.unclear {
				found.HoldingIDs = append(found.HoldingIDs, h.ID)
			}
		}
		for _, sale := range b.sales {
			if _, known := b.currencyOf(sale); !known && sale.AccountID == account.ID {
				found.SaleIDs = append(found.SaleIDs, sale.ID)
			}
		}
		if len(found.HoldingIDs)+len(found.SaleIDs) > 0 {
			out = append(out, found)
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
	// The older forms saved what was typed in cents of the household's currency. 100.00 is 10000 of
	// them, which would be read as 10,000 yen.
	if p.rates.TwoDecimals.Decimals(code) != p.rates.TwoDecimals.Decimals(p.rates.Base) {
		return problem("currency", ProblemDecimals, p.rates.Base)
	}
	code = strings.ToUpper(strings.TrimSpace(code))
	for _, found := range p.unclear([]domain.Account{account}) {
		for _, id := range found.HoldingIDs {
			holding, err := kernel.Require(p.tx, kernel.Holdings, id)
			if err != nil {
				return err
			}
			holding.Currency = code
			if err := kernel.Put(p.tx, kernel.Holdings, holding); err != nil {
				return err
			}
		}
		for _, id := range found.SaleIDs {
			sale, err := kernel.Require(p.tx, kernel.RealizedSales, id)
			if err != nil {
				return err
			}
			sale.Currency = code
			if err := kernel.Put(p.tx, kernel.RealizedSales, sale); err != nil {
				return err
			}
		}
	}
	return nil
}
