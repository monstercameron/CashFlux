// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/store"
)

// Nobody saved the due day and the smallest payment of a card. Its bill of $400.00 on the 5th says both, so the $800.00 of March
// pay the late bill of February and that of March, and only that of April is open. Without them February was overdue for good.
func TestACardWithoutItsDetailsGoesByItsBill(t *testing.T) {
	card := domain.Account{ID: "card", Name: "Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", OpeningBalance: dollars(-6_000_00)}
	c := newDebtHome(t, onDay(2026, 1, 1), store.Dataset{Accounts: []domain.Account{checkingOf(), card},
		Recurring: []domain.Recurring{debtBill("bill", "Card", 400_00, domain.CadenceMonthly, onDay(2026, 1, 5), "card")}})
	c.on(onDay(2026, 1, 5)).send("chk", "card", dollars(400_00), onDay(2026, 1, 5))
	c.on(onDay(2026, 3, 4))
	if got := c.show(c.dues(onDay(2026, 4, 30))); got != "[recurring:bill 02-05 overdue -40000 USD missed=0][recurring:bill 03-05 open -40000 USD missed=0][recurring:bill 04-05 open -40000 USD missed=0]" {
		t.Errorf("before the payment Bills has %s", got)
	}
	c.on(onDay(2026, 3, 5)).send("chk", "card", dollars(800_00), onDay(2026, 3, 5))
	if got := c.show(c.dues(onDay(2026, 4, 30))); got != "[recurring:bill 04-05 open -40000 USD missed=0]" {
		t.Errorf("after the payment Bills has %s", got)
	}
}
