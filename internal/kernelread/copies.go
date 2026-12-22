// SPDX-License-Identifier: MIT

package kernelread

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/dedupe"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// Copies returns the entries of the household that may be there more than once, with what somebody kept
// apart. Those that are still a question are Open of it.
func Copies(r kernel.Reader) ([]dedupe.Copies, error) {
	household, err := kernel.Settings(r)
	if err != nil {
		return nil, err
	}
	books := dedupe.Books{Rates: Rates(household)}
	if books.Transactions, err = kernel.List(r, kernel.Transactions); err != nil {
		return nil, err
	}
	if books.Accounts, err = kernel.List(r, kernel.Accounts); err != nil {
		return nil, err
	}
	if books.Links, err = kernel.List(r, kernel.TxnLinks); err != nil {
		return nil, err
	}
	known := map[string][]string{}
	books.Apart = func(a, b string) (bool, error) {
		others, read := known[a]
		if !read {
			if others, err = Apart(r, a); err != nil {
				return false, err
			}
			known[a] = others
		}
		return slices.Contains(others, b), nil
	}
	return dedupe.Find(books)
}

// Open leaves out the groups that somebody kept apart.
func Open(copies []dedupe.Copies) []dedupe.Copies {
	return slices.DeleteFunc(slices.Clone(copies), func(c dedupe.Copies) bool { return c.Apart })
}

// Apart returns the entries that somebody said are other payments than the given one.
func Apart(r kernel.Reader, entryID string) ([]string, error) {
	text, _, err := kernel.Value(r, kernel.Values, dedupe.ApartName(entryID))
	if err != nil {
		return nil, err
	}
	return dedupe.ReadApart(text)
}
