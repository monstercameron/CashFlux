// SPDX-License-Identifier: MIT

package kernelread

import (
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/ruleapply"
)

// Rules returns what the household's rules depend on. ruleapply.New makes of it the one function
// that decides what they do with a transaction.
func Rules(r kernel.Reader) (ruleapply.Household, error) {
	var h ruleapply.Household
	household, err := kernel.Settings(r)
	if err != nil {
		return h, err
	}
	h.Currency = household.BaseCurrency
	if h.Rules, err = kernel.List(r, kernel.Rules); err != nil {
		return h, err
	}
	if h.Categories, err = kernel.List(r, kernel.Categories); err != nil {
		return h, err
	}
	if h.Accounts, err = kernel.List(r, kernel.Accounts); err != nil {
		return h, err
	}
	if h.Members, err = kernel.List(r, kernel.Members); err != nil {
		return h, err
	}
	h.Names, err = kernel.List(r, kernel.PayeeAliases)
	return h, err
}
