// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

// What the bank or a shop charges on a card is no payment to the card, also when it is as much as the bill for the card, is in
// its category, and comes on its day. Until the bill is paid from the bank account, Bills, Home and Budgets still ask for it.
func TestWhatIsChargedOnACardPaysNoBillOfThatCard(t *testing.T) {
	for _, itself := range []int64{0, 400_00} {
		for _, name := range []string{"Interest", "Late fee", "Shop", "Extra payment"} {
			t.Run(fmt.Sprintf("%s, and the card asks for %d itself", name, itself), func(t *testing.T) {
				c := extraBill(t, nil)
				card, _ := domain.AccountByID(c.app.Accounts(), "card")
				card.MinPayment, card.Scope = dollars(itself), domain.ScopeShared
				c.must(c.app.PutAccount(card))
				if itself > 0 {
					c.pays(1, 5, itself)
				}
				c.on(onDay(2026, 1, 19))
				c.must(c.app.PutTransaction(domain.Transaction{ID: "charge", AccountID: "card", CategoryID: "debt", Payee: name, Desc: name, Date: onDay(2026, 1, 19), Amount: dollars(-98_00)}))
				_, err := c.h.Recurring.Match(t.Context())
				c.must(err)
				asks := func(when string, want int64) {
					t.Helper()
					if got := c.home().Spendable.BillsTotal.Amount; got != want {
						t.Errorf("%s, Home takes %d off for bills, want %d, and Bills has %s", when, got, want, c.show(c.dues(onDay(2026, 1, 31))))
					}
				}
				asks("before the bill is paid", 100_00)
				offer, err := c.h.Transactions.LinkOffer(t.Context(), "charge", "")
				c.must(err)
				for _, group := range offer {
					if slices.ContainsFunc(group.Choices, func(choice transactions.LinkChoice) bool { return choice.RecordID == "extra" }) {
						t.Error("the charge is offered as the payment of the bill")
					}
				}
				c.pays(1, 20, 100_00)
				asks("once it is paid", 0)
			})
		}
	}
}

// The interest of another card is no payment either. What somebody enters there as the payment of the bill is one.
func TestTheInterestOfAnotherCardPaysNoBill(t *testing.T) {
	for name, open := range map[string]int64{"Interest": 100_00, "Late fee": 100_00, "Extra payment": 0} {
		t.Run(name, func(t *testing.T) {
			c := extraBill(t, nil)
			card, _ := domain.AccountByID(c.app.Accounts(), "card")
			card.ID, card.Name, card.Scope, card.MinPayment = "other", "Other", domain.ScopeShared, dollars(0)
			c.must(c.app.PutAccount(card))
			c.pays(1, 5, 400_00)
			c.on(onDay(2026, 1, 20))
			c.must(c.app.PutTransaction(domain.Transaction{ID: "charge", AccountID: "other", CategoryID: "debt", Payee: name, Desc: name, Date: onDay(2026, 1, 19), Amount: dollars(-100_00)}))
			_, err := c.h.Recurring.Match(t.Context())
			c.must(err)
			if got := c.home().Spendable.BillsTotal.Amount; got != open {
				t.Errorf("Home takes %d off for bills, want %d", got, open)
			}
			if got, _ := c.page(onDay(2026, 1, 1), onDay(2026, 1, 31)); got != (goneDue{100_00, open}) {
				t.Errorf("Budgets counts %v, want $100.00 spent and %d to pay", got, open)
			}
		})
	}
}
