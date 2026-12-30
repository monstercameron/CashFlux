// SPDX-License-Identifier: MIT

package accounts

import (
	"strings"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
)

// pointBank writes the bank of an account into its form by its id, also when the account has only the name of it.
func pointBank(k kernelread.BankBook, form *accountedit.Details, account domain.Account) {
	if bank := k.Of(account); bank.ID != "" {
		form.InstitutionID, form.Institution = bank.ID, ""
	}
}

// joinBank makes a record the bank of the accounts that have only one of its names.
func joinBank(tx *kernel.Tx, institutionID string, names ...string) error {
	accounts, err := kernel.List(tx, kernel.Accounts)
	if err != nil {
		return err
	}
	book, err := kernelread.ReadBankBook(tx)
	if err != nil {
		return err
	}
	joins := map[string]bool{}
	for _, name := range names {
		if name = strings.TrimSpace(name); name != "" {
			joins[bankGroupID(name)] = true
		}
	}
	for _, account := range accounts {
		if book.HasID(account.InstitutionID) || !joins[bankGroupID(strings.TrimSpace(account.Institution))] {
			continue
		}
		account.InstitutionID, account.Institution = institutionID, ""
		if err := kernel.Put(tx, kernel.Accounts, account); err != nil {
			return err
		}
	}
	return nil
}
