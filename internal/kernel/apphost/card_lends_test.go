// SPDX-License-Identifier: MIT

package apphost

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// Every month the first card asks for $400.00 itself and gets it from the second card, and its extra bill of $100.00 is paid from the bank.
// The second card asks for $200.00 and gets $600.00 from the bank, so it is paid back in full. $700.00 leave the bank account each month.
// The budget has the $100.00 and the bill for the second card, because what a card asks for itself is in no budget, and of $5,000.00 with
// $2,000.00 of spending $2,300.00 are left for goals. It makes no difference whether a bill is planned for the second card.
func TestAnExtraBillOfACardWhoseOwnPaymentAnotherCardPays(t *testing.T) {
	for name, planned := range map[string]bool{"a bill is planned for the second card": true, "the second card has no bill": false} {
		t.Run(name, func(t *testing.T) {
			c := extraBill(t, nil)
			c.must(c.app.PutAccount(domain.Account{ID: "second", Name: "Second", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD",
				OpeningBalance: dollars(-9_000_00), DueDayOfMonth: 20, MinPayment: dollars(200_00)}))
			want := goneDue{100_00, 0}
			if planned {
				bill := monthlyBill("of the second", 200_00, onDay(2026, 1, 20))
				bill.PaysAccountID, bill.CategoryID = "second", "debt"
				c.must(c.app.PutRecurring(bill))
				want.gone = 300_00
			}
			for m := time.January; m <= time.March; m++ {
				c.on(onDay(2026, m, 1))
				c.must(c.app.PutTransaction(domain.Transaction{ID: "in" + m.String(), AccountID: "chk", CategoryID: "pay", Date: c.now, Amount: dollars(5_000_00), Payee: "Work", Desc: "Work"}))
				c.must(c.app.PutTransaction(domain.Transaction{ID: "out" + m.String(), AccountID: "chk", CategoryID: "shop", Date: c.now, Amount: dollars(-2_000_00), Payee: "Shop", Desc: "Shop"}))
				c.moves("second", "card", m, 5, dollars(400_00))
				c.pays(m, 20, 100_00)
				c.moves("chk", "second", m, 20, dollars(600_00))
			}
			c.on(onDay(2026, 3, 31))
			if got := c.periods("b", onDay(2026, 1, 1)); !slices.Equal(got, []goneDue{want, want, want}) {
				t.Errorf("the months count %v, want %v in each", got, want)
			}
			if got := c.home().Spendable.BillsTotal.Amount; got != 0 {
				t.Errorf("Home takes %d off for bills, want nothing", got)
			}
			c.on(onDay(2026, 4, 1)).usual(2_300_00, 700_00)
		})
	}
}
