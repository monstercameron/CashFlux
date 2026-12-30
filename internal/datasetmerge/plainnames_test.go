// SPDX-License-Identifier: MIT

package datasetmerge

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/store"
)

// The household that joins can be the work of a program or an earlier version. "Food" with a NUL in it looked like the
// other "Food" and was not.
func TestJoiningCleansNames(t *testing.T) {
	food := func(id, name string) domain.Category {
		return domain.Category{ID: id, Name: name, Kind: domain.KindExpense}
	}
	accounts := []domain.Account{{ID: "a", Name: "Check\ning", Currency: "USD"}}
	paid := payment("p", "a", 500)
	paid.CategoryID, paid.Payee = "out", "Ba\x00ker\n"
	// Both have the account. In only one of them the name of "both" was mended.
	own := store.Dataset{Categories: []domain.Category{food("both", "Food")}, Accounts: accounts}
	other := store.Dataset{Categories: []domain.Category{food("both", "Fo\x00od"), food("out", "Eating\r\nout")}, Accounts: accounts,
		Transactions: []domain.Transaction{paid}}
	for name, sides := range map[string][2]store.Dataset{"into the mended one": {own, other}, "the other way": {other, own}} {
		ds, _ := merged(t, written(t, sides[0]), written(t, sides[1]))
		var names []string
		for _, c := range ds.Categories {
			names = append(names, c.Name)
		}
		slices.Sort(names)
		if !slices.Equal(names, []string{"Eating out", "Food"}) {
			t.Errorf("%s: categories %q", name, names)
		}
		if len(ds.Accounts) != 1 || ds.Accounts[0].Name != "Check ing" {
			t.Errorf("%s: accounts %+v", name, ds.Accounts)
		}
		if len(ds.Transactions) != 1 || ds.Transactions[0].Payee != "Baker" {
			t.Errorf("%s: payments %+v", name, ds.Transactions)
		}
	}
}
