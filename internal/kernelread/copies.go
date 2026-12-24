// SPDX-License-Identifier: MIT

package kernelread

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dedupe"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/payeealias"
)

// Copies returns the entries of the household that may be there more than once, with what somebody kept
// apart. Those that are still a question are Open of it.
func Copies(r kernel.Reader) ([]dedupe.Copies, error) {
	household, err := kernel.Settings(r)
	if err != nil {
		return nil, err
	}
	transactions, err := kernel.List(r, kernel.Transactions)
	if err != nil {
		return nil, err
	}
	accounts, err := kernel.List(r, kernel.Accounts)
	if err != nil {
		return nil, err
	}
	links, err := kernel.List(r, kernel.TxnLinks)
	if err != nil {
		return nil, err
	}
	recurring, err := kernel.List(r, kernel.Recurring)
	if err != nil {
		return nil, err
	}
	return CopiesFrom(r, transactions, accounts, links, recurring, Rates(household))
}

// CopiesFrom is Copies using already-loaded slices so callers do not clone every table again.
func CopiesFrom(r kernel.Reader, transactions []domain.Transaction, accounts []domain.Account, links []domain.TxnLink, recurring []domain.Recurring, rates currency.Rates) ([]dedupe.Copies, error) {
	aliases, err := kernel.List(r, kernel.PayeeAliases)
	if err != nil {
		return nil, err
	}
	books := dedupe.Books{
		Transactions: transactions,
		Accounts:     accounts,
		Links:        links,
		Recurring:    recurring,
		Rates:        rates,
		Name:         payeealias.NewResolver(aliases).Resolve,
	}
	return CopiesWith(r, books)
}

// CopiesWith runs dedupe.Find on already-loaded books, reading Recurring, Apart and ApartNames from r.
func CopiesWith(r kernel.Reader, books dedupe.Books) ([]dedupe.Copies, error) {
	var err error
	if books.Recurring, err = kernel.List(r, kernel.Recurring); err != nil {
		return nil, err
	}
	books.Apart, books.ApartNames = saidApart(r, dedupe.ApartName), saidApart(r, dedupe.ApartNamesName)
	return dedupe.Find(books)
}

// saidApart looks up whether two entries or two names were kept apart, and reads each value once.
func saidApart(r kernel.Reader, name func(string) string) func(a, b string) (bool, error) {
	known := map[string][]string{}
	return func(a, b string) (bool, error) {
		others, read := known[a]
		if !read {
			var err error
			if others, err = readApart(r, name(a)); err != nil {
				return false, err
			}
			known[a] = others
		}
		return slices.Contains(others, b), nil
	}
}

// Open leaves out the groups that somebody kept apart.
func Open(copies []dedupe.Copies) []dedupe.Copies {
	return slices.DeleteFunc(slices.Clone(copies), func(c dedupe.Copies) bool { return c.Apart })
}

// Apart returns the entries that somebody said are other payments than the given one.
func Apart(r kernel.Reader, entryID string) ([]string, error) {
	return readApart(r, dedupe.ApartName(entryID))
}

// ApartNames returns the names that somebody said are other payees than the given one.
func ApartNames(r kernel.Reader, name string) ([]string, error) {
	return readApart(r, dedupe.ApartNamesName(name))
}

func readApart(r kernel.Reader, value string) ([]string, error) {
	text, _, err := kernel.Value(r, kernel.Values, value)
	if err != nil {
		return nil, err
	}
	return dedupe.ReadApart(text)
}
