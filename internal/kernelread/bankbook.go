// SPDX-License-Identifier: MIT

package kernelread

import (
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/institution"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// BankBook resolves which bank an account is held at. An account names its bank by the id of a
// directory record or, when nobody has entered more about it than a name, by that name alone.
type BankBook struct {
	byID   map[string]domain.Institution
	byName map[string]domain.Institution
}

// NewBankBook indexes directory records by ID and by normalized GroupID (first by sorted name wins).
func NewBankBook(records []domain.Institution) BankBook {
	sorted := slices.Clone(records)
	institution.SortByName(sorted)
	out := BankBook{byID: domain.InstitutionByID(sorted), byName: map[string]domain.Institution{}}
	for _, record := range sorted {
		if clean := record.CleanName(); clean != "" {
			key := institution.GroupID(clean)
			if _, exists := out.byName[key]; !exists {
				out.byName[key] = record
			}
		}
	}
	return out
}

// ReadBankBook reads the household's institutions and indexes them in a BankBook.
func ReadBankBook(r kernel.Reader) (BankBook, error) {
	records, err := kernel.List(r, kernel.Institutions)
	return NewBankBook(records), err
}

// Of returns the bank of account. One known only by name has no ID, and without a bank both ID and
// Name are empty.
func (k BankBook) Of(account domain.Account) domain.Institution {
	if record, ok := k.byID[account.InstitutionID]; ok {
		return record
	}
	name := strings.TrimSpace(account.Institution)
	if name == "" {
		return domain.Institution{}
	}
	if record, ok := k.byName[institution.GroupID(name)]; ok {
		return record
	}
	return domain.Institution{Name: name}
}

// HasID reports whether id names a directory record in k.
func (k BankBook) HasID(id string) bool {
	_, ok := k.byID[id]
	return ok
}
