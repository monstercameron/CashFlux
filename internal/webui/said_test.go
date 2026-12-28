// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The drawer of an account names what came and went by transfers, and never says that nothing did.
func TestAnAccountNamesItsTransfers(t *testing.T) {
	c := atNoon(t)
	for address, want := range map[string]string{
		"/accounts?open=sav":   "Transfers brought $243 this month.",
		"/accounts?open=chk":   "In $3,260.06 and out $187.41 this month, without transfers. Transfers took $2,149 this month.",
		"/accounts?open=joint": "1 entry is left out of reports and is not in this.",
		"/accounts?open=eur":   "In €417.19 and out €97.51 this month.",
	} {
		said := c.says(t, address)
		mustSay(t, address, said, want)
		mustNotSay(t, address, said, "No money in or out")
	}
}

// Home does not say that nothing was spent when it cannot say how much.
func TestSpendingWithoutARateIsNotNothing(t *testing.T) {
	books := livedBooks()
	books.Transactions = []domain.Transaction{{ID: "swiss", AccountID: "chf", CategoryID: "shop", Payee: "Zurich Markt", Desc: "Zurich Markt", Date: dayOf(2026, 3, 11), Amount: money.New(-1913, "CHF")}}
	books.TxnLinks = nil
	c := newLived(t, books, dayOf(2026, 3, 18).Add(12*time.Hour))
	mustNotSay(t, "Home", c.says(t, "/"), "Nothing has been spent yet this month")
}
