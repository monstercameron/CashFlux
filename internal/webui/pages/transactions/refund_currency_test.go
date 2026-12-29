// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// A refund link across two currencies does not convert inside the link; both drawers say why
// instead of showing $0.00, and drop the prompt once the refund is marked as money back.
func TestCrossCurrencyRefundDrawerSaysWhy(t *testing.T) {
	app := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, domain.Account{
		ID: "eur", Name: "Euro", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "EUR", OpeningBalance: money.New(500_00, "EUR"),
	})
	purchase := domain.Transaction{ID: "hotel", AccountID: "checking", Date: march(6), Payee: "Hotel", Desc: "Hotel", Amount: usd(-100_00), CategoryID: "food"}
	refund := domain.Transaction{ID: "hotel-back", AccountID: "eur", Date: march(7), Payee: "Hotel", Desc: "Hotel", Amount: money.New(30_00, "EUR"), CategoryID: "food"}
	same := domain.Transaction{ID: "coat", AccountID: "checking", Date: march(6), Payee: "Coat", Desc: "Coat", Amount: usd(-100_00), CategoryID: "food"}
	sameBack := domain.Transaction{ID: "coat-back", AccountID: "checking", Date: march(7), Payee: "Coat", Desc: "Coat", Amount: usd(30_00), CategoryID: "food"}
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, purchase, refund, same, sameBack)
	kerneltest.Seed(t, app.Fixture, kernel.TxnLinks,
		domain.TxnLink{ID: "l-fx", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"hotel", "hotel-back"}},
		domain.TxnLink{ID: "l-same", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"coat", "coat-back"}},
	)

	const first = "This refund is in another currency, so it is not taken off the purchase."
	const second = "Mark it as money back to count it."

	// Same currency stays as before.
	ss := real(t, app, "/transactions?open=coat")
	ss.WaitFor("same currency link", has(ss, "Belongs to", "$30.00"))
	if strings.Contains(ss.Text(), first) {
		t.Errorf("same-currency refund showed other-currency notice: %s", dialogText(ss))
	}

	// Cross-currency, unmarked: both drawers show both sentences and no $0.00.
	for _, id := range []string{"hotel", "hotel-back"} {
		s := real(t, app, "/transactions?open="+id)
		s.WaitFor("belongs section", has(s, "Belongs to", "Hotel"))
		text := dialogText(s)
		if !strings.Contains(text, first+" "+second) || strings.Contains(text, "$0.00") || strings.Contains(text, "€0.00") {
			t.Errorf("unmarked %s drawer = %q", id, text)
		}
	}

	// Cross-currency, marked as money back: both drawers show only the first sentence.
	refund.MoneyBack = true
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, refund)
	for _, id := range []string{"hotel", "hotel-back"} {
		s := real(t, app, "/transactions?open="+id)
		s.WaitFor("belongs section", has(s, "Belongs to", "Hotel"))
		text := dialogText(s)
		if !strings.Contains(text, first) || strings.Contains(text, second) || strings.Contains(text, "$0.00") || strings.Contains(text, "€0.00") {
			t.Errorf("marked %s drawer = %q", id, text)
		}
	}
}

func TestCrossCurrencyRefundCanBeMarkedMoneyBackInEditForm(t *testing.T) {
	app := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, domain.Account{
		ID: "eur", Name: "Euro", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "EUR", OpeningBalance: money.New(500_00, "EUR"),
	})
	purchase := domain.Transaction{ID: "hotel", AccountID: "checking", Date: march(6), Payee: "Hotel", Desc: "Hotel", Amount: usd(-100_00), CategoryID: "food"}
	refund := domain.Transaction{ID: "hotel-back", AccountID: "eur", Date: march(7), Payee: "Hotel", Desc: "Hotel", Amount: money.New(30_00, "EUR"), CategoryID: "food"}
	same := domain.Transaction{ID: "coat", AccountID: "checking", Date: march(6), Payee: "Coat", Desc: "Coat", Amount: usd(-100_00), CategoryID: "food"}
	sameBack := domain.Transaction{ID: "coat-back", AccountID: "checking", Date: march(7), Payee: "Coat", Desc: "Coat", Amount: usd(30_00), CategoryID: "food"}
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, purchase, refund, same, sameBack)
	kerneltest.Seed(t, app.Fixture, kernel.TxnLinks,
		domain.TxnLink{ID: "l-fx", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"hotel", "hotel-back"}},
		domain.TxnLink{ID: "l-same", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"coat", "coat-back"}},
	)

	// Same-currency linked refund stays without the Money back switch.
	sSame := real(t, app, "/transactions?edit=coat-back")
	waitDialogForm(sSame)
	if strings.Contains(dialogText(sSame), "Money back") {
		t.Errorf("same-currency refund edit form should hide Money back switch: %s", dialogText(sSame))
	}

	// Cross-currency linked refund shows the Money back switch and saves MoneyBack=true.
	sFX := real(t, app, "/transactions?edit=hotel-back")
	waitDialogForm(sFX)
	if !strings.Contains(dialogText(sFX), "Money back") {
		t.Fatalf("cross-currency refund edit form hides Money back switch: %s", dialogText(sFX))
	}
	sw := sFX.Find("switch", "Money back")
	sFX.User.Click(sw)
	press(t, sFX, "Save changes")
	sFX.WaitFor("saved", func() bool { return stored(t, app, "hotel-back").MoneyBack })

	const prompt = "Mark it as money back to count it."
	for _, id := range []string{"hotel", "hotel-back"} {
		s := real(t, app, "/transactions?open="+id)
		s.WaitFor("belongs section", has(s, "Belongs to", "Hotel"))
		if strings.Contains(dialogText(s), prompt) {
			t.Errorf("%s drawer still prompts after marking money back: %s", id, dialogText(s))
		}
	}
}
