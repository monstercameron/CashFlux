// SPDX-License-Identifier: MIT

package store

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
)

// An account of an older version names no currency, and neither do its payments. Both are in the one that the household
// counted in, so that the account still has a balance.
func TestAnAccountWithoutACurrencyKeepsItsBalance(t *testing.T) {
	ds, err := Import([]byte(`{"schemaVersion":3,"settings":{"baseCurrency":"EUR"},
		"accounts":[{"id":"old","name":"Old","openingBalance":{"Amount":0,"Currency":""}},
			{"id":"yen","name":"Yen","currency":"JPY","openingBalance":{"Amount":500,"Currency":"JPY"}}],
		"transactions":[{"id":"a","accountId":"old","date":"2026-04-03T00:00:00Z","desc":"a","amount":{"Amount":25000,"Currency":""}},
			{"id":"b","accountId":"old","date":"2026-04-04T00:00:00Z","desc":"b","amount":{"Amount":-1050,"Currency":"EUR"}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	balances, err := ledger.Balances(ds.Accounts, ds.Transactions)
	if err != nil {
		t.Fatal(err)
	}
	if balances["old"] != money.New(239_50, "EUR") || balances["yen"] != money.New(500, "JPY") {
		t.Errorf("the balances are %v", balances)
	}
}
