// SPDX-License-Identifier: MIT

package kernelread_test

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
)

// Books reads every kind of record that the checks look at, and never stands for records that it
// could not read.
func TestBooks(t *testing.T) {
	f := seeded(t)
	f.Store.Write(t, "appkv", bills.PaidKey, `{"recurring:rent|2026-03-01":1772323200}`)
	books := read(t, f, func(r kernel.Reader) (integrity.Input, error) { return kernelread.Books(r, day(31)) })
	if len(books.Accounts) != 2 || len(books.Transactions) != 3 || len(books.Budgets) != 1 || len(books.Links) != 1 || len(books.Paid) != 1 {
		t.Errorf("got %+v", books)
	}
	if books.Rates.Base != "EUR" || !books.Rates.Has("USD") || !books.Today.Equal(day(31)) {
		t.Errorf("rates %+v on %v", books.Rates, books.Today)
	}
	if found := integrity.Run(books); len(found) != 0 {
		t.Errorf("books that tie out: %v", found)
	}

	books.Transactions = slices.Clone(books.Transactions)
	books.Transactions[0].SetSplits([]domain.CategorySplit{{Amount: books.Transactions[0].Amount}, {Amount: books.Transactions[0].Amount}})
	if found := integrity.Run(books); len(found) != 1 || found[0].Check != integrity.CheckSplitSum {
		t.Errorf("a split that adds up to twice its transaction: %v", found)
	}
}
