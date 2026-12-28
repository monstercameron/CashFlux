// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"context"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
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

// Small things that a page said wrong.
func TestWordsOnThePages(t *testing.T) {
	c := atNoon(t)
	mustNotSay(t, "Reports", c.says(t, "/reports?months=all"), "..")
	mustSay(t, "Reports", c.says(t, "/reports?months=all"), "You kept $5,759 in all, with March so far. Without CHF")
	mustSay(t, "Reports, how it is computed", c.says(t, "/reports?view=full"), "The same amount can have a point more or less in another list.")
	if known, unknown := c.says(t, "/reports?view=full"), c.says(t, "/reports?view=full&by=zzz"); known != unknown {
		t.Error("a word nobody knows changes the full report")
	}
	mustSay(t, "a payment dated ahead", c.says(t, "/transactions?open=ahead"), "$483.29 goes to Sky Airlines on Mar 27.")
	mustNotSay(t, "a payment dated ahead", c.says(t, "/transactions?open=ahead"), "You spent $483.29")
	spanish := c.open(t, "/", "es")
	mustNotSay(t, "Inicio", oneLine(spanish.said()), "Shopping no se pueden calcular")
}

// The list shows payments of 9,000 or more, and the main currency becomes the yen, which has no cents. The open page
// then lists the payments of ¥9,000 or more, as one does that is opened now. It looked for ¥900,000.
func TestAnAmountToFilterByIsInTheMainCurrencyOfNow(t *testing.T) {
	c := followed(t, nil)
	open := map[string]*livedScreen{}
	for _, address := range []string{"/transactions?min=9000", "/transactions?max=9000"} {
		open[address] = c.open(t, address, "en")
	}
	draft := settings.BaseDraft{Code: "JPY"}
	change := must[settings.BaseChange](t)(c.host.Settings.PreviewBase(t.Context(), draft))
	done(t, func(ctx context.Context) (kernel.Receipt, error) {
		return c.host.Settings.SetBase(ctx, draft, change.Stamp)
	})
	for address, s := range open {
		s.settle()
		mustSay(t, address, s.said(), "transactions match")
		if was, want := s.said(), c.open(t, address, "en").said(); was != want {
			t.Errorf("%s, open while the main currency became the yen:\n%s", address, differs(was, want))
		}
	}
}
