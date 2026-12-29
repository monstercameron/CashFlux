// SPDX-License-Identifier: MIT

package accounts

import (
	"strings"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/institution"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// bankbook says which bank an account is held at. An account names its bank by the id of a record or, when nobody has
// entered more about it than a name, by that name alone. The page, the list of banks and the forms all ask here, so that
// one name is one bank everywhere.
type bankbook struct {
	byID map[string]domain.Institution
	// byName has the first record of each name, by the id of its accounts in the page.
	byName map[string]domain.Institution
}

func bankbookOf(records []domain.Institution) bankbook {
	records = append([]domain.Institution(nil), records...)
	institution.SortByName(records)
	out := bankbook{byID: domain.InstitutionByID(records), byName: map[string]domain.Institution{}}
	for _, record := range records {
		key := bankGroupID(record.CleanName())
		if _, there := out.byName[key]; !there && record.CleanName() != "" {
			out.byName[key] = record
		}
	}
	return out
}

func readBankbook(r kernel.Reader) (bankbook, error) {
	records, err := kernel.List(r, kernel.Institutions)
	return bankbookOf(records), err
}

// of is the bank of an account. One that is only a name has no id, and without a bank the name is empty as well.
func (k bankbook) of(account domain.Account) domain.Institution {
	if record, there := k.byID[account.InstitutionID]; there {
		return record
	}
	name := strings.TrimSpace(account.Institution)
	if record, there := k.byName[bankGroupID(name)]; there {
		return record
	}
	return domain.Institution{Name: name}
}

// point writes the bank of an account into its form by its id, also when the account has only the name of it.
func (k bankbook) point(form *accountedit.Details, account domain.Account) {
	if bank := k.of(account); bank.ID != "" {
		form.InstitutionID, form.Institution = bank.ID, ""
	}
}

// joinBank makes a record the bank of the accounts that have only one of its names.
func joinBank(tx *kernel.Tx, institutionID string, names ...string) error {
	accounts, err := kernel.List(tx, kernel.Accounts)
	if err != nil {
		return err
	}
	book, err := readBankbook(tx)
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
		if _, has := book.byID[account.InstitutionID]; has || !joins[bankGroupID(strings.TrimSpace(account.Institution))] {
			continue
		}
		account.InstitutionID, account.Institution = institutionID, ""
		if err := kernel.Put(tx, kernel.Accounts, account); err != nil {
			return err
		}
	}
	return nil
}
