// SPDX-License-Identifier: MIT

package webui

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// wrongRecords are households with one record that cannot be right, and what the app says about it above every page.
var wrongRecords = map[string]struct {
	spoil func(ds *store.Dataset)
	says  string
	at    string // where the record itself is put right
}{
	"a transaction in another currency than its account": {spoiledEntry(money.New(-2500, "EUR")), "The transaction “Odd one” is in another currency", "/transactions?open=odd"},
}

func spoiledEntry(amount money.Money) func(ds *store.Dataset) {
	return func(ds *store.Dataset) {
		ds.Transactions = append(ds.Transactions, domain.Transaction{ID: "odd", AccountID: "chk", Payee: "Odd one", Date: dayOf(2026, 3, 10), Amount: amount, Cleared: true, CategoryID: "food"})
	}
}

// One record that cannot be right closes no page, and the app names it.
func TestEveryPageOpensWithARecordThatCannotBeRight(t *testing.T) {
	for name, c := range wrongRecords {
		t.Run(name, func(t *testing.T) {
			ds := livedBooks()
			c.spoil(&ds)
			app := newLived(t, ds, dayOf(2026, 3, 18).Add(12*time.Hour))
			for _, address := range append(wholeApp(), c.at) {
				said := app.open(t, address, "en").HTML()
				for _, bad := range notLoaded {
					if strings.Contains(said, bad) {
						t.Errorf("%s: %s", address, bad)
					}
				}
				if !strings.Contains(said, c.says) {
					t.Errorf("%s does not say %q", address, c.says)
				}
			}
		})
	}
}
