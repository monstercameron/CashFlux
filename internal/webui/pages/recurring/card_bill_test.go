// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package recurring_test

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestMakeBillFromCardKeepsCardAndLeavesCashAlone(t *testing.T) {
	app := household(t, 42_685_54)
	app.Clock.Set(time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC))
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, domain.Account{
		ID: "acct-card", Name: "Rewards Credit Card", Type: domain.TypeCreditCard, Class: domain.ClassLiability,
		LiabilitySign: domain.LiabilityNegativeOwed, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Currency: "USD", OpeningBalance: usd(-500_00),
	})
	href := "/recurring?open=new&startTitle=DoorDash&startAmount=90.00&startCurrency=USD&startAccount=acct-card&startDay=2026-12-30&startWay=out"
	s := open(t, app, href)
	s.WaitFor("form open", func() bool { return s.Field("Name").Value() == "DoorDash" })
	s.PressInDrawer("Add bill")
	s.WaitFor("saved", has(s, "DoorDash"))

	all := kerneltest.All(t, app.Fixture, kernel.Recurring)
	if len(all) != 1 || all[0].AccountID != "acct-card" {
		t.Fatalf("saved bill lost its card: %+v", all)
	}
	s.WaitFor("charged to card", has(s, "Charged to Rewards Credit Card"))
	if !strings.Contains(s.Text(), "$42,685.54 left") {
		t.Errorf("card bill lowered cash left: %s", s.Text())
	}

	// Editing the saved card bill still shows the card in Paid from.
	s = open(t, app, "/recurring?edit="+all[0].ID)
	s.WaitFor("edit form", func() bool { return s.Field("Name").Value() == "DoorDash" })
	if got := s.Field("Paid from").Value(); got != "Rewards Credit Card" {
		t.Errorf("edit form Paid from = %q, want Rewards Credit Card", got)
	}
}

func TestMakeBillFromEuroCardPrefillsAmountAndCard(t *testing.T) {
	app := household(t, 2_380_00)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, domain.Account{
		ID: "eur-card", Name: "Euro Card", Type: domain.TypeCreditCard, Class: domain.ClassLiability,
		LiabilitySign: domain.LiabilityNegativeOwed, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Currency: "EUR", OpeningBalance: money.New(-200_00, "EUR"),
	})
	href := "/recurring?open=new&startTitle=Berlin+Gym&startAmount=85.00&startCurrency=EUR&startAccount=eur-card&startDay=2026-03-25&startWay=out"
	s := open(t, app, href)
	s.WaitFor("form open", func() bool { return s.Field("Name").Value() == "Berlin Gym" })
	if got := s.Field("Amount").Value(); got != "85.00" {
		t.Errorf("EUR card Amount = %q, want 85.00", got)
	}
	if got := s.Field("Paid from").Value(); got != "Euro Card" {
		t.Errorf("EUR card Paid from = %q, want Euro Card", got)
	}
}

func TestCardOfferOnBillsAndThingsToCheckWithUndo(t *testing.T) {
	app := household(t, 42_685_54, domain.Recurring{
		ID: "doordash", Label: "DoorDash", Amount: usd(-90_00), Cadence: domain.CadenceMonthly, NextDue: day(3, 25),
	})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, domain.Transaction{
		ID: "dd-1", AccountID: "card", Date: day(2, 25), Payee: "DoorDash", Desc: "DoorDash", Amount: usd(-90_00),
	})

	// Bills notices the card offer without changing the bill.
	s := open(t, app, "/recurring")
	s.WaitFor("card offer notice", has(s, "DoorDash was paid only with Sapphire Card."))
	if got := saved(t, app, "doordash").AccountID; got != "" {
		t.Fatalf("opening Bills mutated AccountID to %q", got)
	}

	// Opening Things to check offers Use Sapphire Card and Leave as is.
	s = open(t, app, "/recurring?open=check")
	s.WaitFor("card offer group", has(s, "Paid with a card", "1 payment, made with Sapphire Card."))
	s.Press("button", "Use Sapphire Card for DoorDash")
	s.WaitFor("assigned", has(s, "DoorDash is now paid with Sapphire Card"))
	if got := saved(t, app, "doordash").AccountID; got != "card" {
		t.Fatalf("AccountID after Use = %q, want card", got)
	}

	// Undo puts it back without an account and restores the offer.
	s.Press("button", "Undo")
	s.WaitFor("offer restored", has(s, "Paid with a card"))
	if got := saved(t, app, "doordash").AccountID; got != "" {
		t.Fatalf("AccountID after Undo = %q, want empty", got)
	}

	// Leave as is dismisses it once; bill stays without an account.
	s.Press("button", "Leave DoorDash without an account")
	s.WaitFor("dismissed", has(s, "DoorDash left without an account"))
	s.WaitFor("offer gone", lacks(s, "Paid with a card"))
	if got := saved(t, app, "doordash").AccountID; got != "" {
		t.Fatalf("AccountID after Leave as is = %q, want empty", got)
	}
}

// The form keeps the payment that a bill is made from, also when the bill gets another name.
func TestMakeBillUnderAnotherNameKeepsThePayment(t *testing.T) {
	app := household(t, 2_380_00)
	paid := time.Date(2026, time.December, 5, 0, 0, 0, 0, time.UTC)
	app.Clock.Set(time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC))
	account := kerneltest.All(t, app.Fixture, kernel.Accounts)[0].ID
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, domain.Transaction{ID: "iron", AccountID: account, Date: paid, Desc: "SQ *IRONWORKS", Amount: usd(-30_00)})
	s := open(t, app, "/recurring?open=new&startTitle=SQ+IRONWORKS&startAmount=30.00&startCurrency=USD&startAccount="+account+"&startDay=2027-01-05&startWay=out&startPaidWith=iron")
	s.WaitFor("form open", func() bool { return s.Field("Name").Value() == "SQ IRONWORKS" })
	s.Field("Name").Input("Gym")
	s.PressInDrawer("Add bill")
	s.WaitFor("saved", has(s, "Gym"))
	links := kerneltest.All(t, app.Fixture, kernel.TxnLinks)
	if len(links) != 1 || links[0].Primary() != "iron" || !links[0].OccurrenceDate.Equal(paid) {
		t.Errorf("links = %+v, want the payment of December 5", links)
	}
}
