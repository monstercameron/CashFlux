// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// On May 1 a usual month is one of February to April. $245.00 go to a card in each month, for its bill, and its interest is a part of
// them, whenever the bank charged how much of it. So a month costs $245.00 more than the $2,000.00 in cash, and what was bought.
func TestUnevenInterestOfACardChangesNoUsualMonth(t *testing.T) {
	type charge struct {
		month  time.Month
		day    int
		amount int64
	}
	const jan, feb, mar, apr, may = time.January, time.February, time.March, time.April, time.May
	for name, has := range map[string]struct {
		charged []charge
		name    string
		bought  [5]int64 // by month, from January on
		later   bool     // what was bought is paid in the next month
		more    int64    // what a month has of that
	}{
		"in January only":                 {charged: []charge{{jan, 2, 25_00}}},
		"the day before the months":       {charged: []charge{{jan, 31, 200_00}}},
		"on their first day":              {charged: []charge{{feb, 1, 200_00}}},
		"on their last day":               {charged: []charge{{apr, 30, 200_00}}},
		"the day after them":              {charged: []charge{{may, 1, 200_00}}},
		"another amount every month":      {charged: []charge{{jan, 2, 90_00}, {feb, 2, 10_00}, {mar, 2, 60_00}, {apr, 2, 20_00}}},
		"a late fee in January":           {charged: []charge{{jan, 20, 35_00}}, name: "Late fee"},
		"with purchases":                  {charged: []charge{{jan, 2, 90_00}, {mar, 2, 60_00}}, bought: [5]int64{100_00, 300_00, 200_00, 400_00}, more: 300_00},
		"with purchases paid a month on":  {charged: []charge{{jan, 2, 90_00}, {mar, 2, 60_00}}, bought: [5]int64{100_00, 100_00, 100_00, 100_00}, later: true, more: 100_00},
		"more was bought in January then": {charged: []charge{{jan, 2, 90_00}, {mar, 2, 60_00}}, bought: [5]int64{400_00, 100_00, 100_00, 100_00}, later: true, more: 100_00},
	} {
		t.Run(name, func(t *testing.T) {
			bill := monthlyBill("bill", 245_00, onDay(2026, 1, 10))
			bill.PaysAccountID, bill.CategoryID = "card", "debt"
			set := store.Dataset{Recurring: []domain.Recurring{bill}, Accounts: []domain.Account{checkingOf(), {ID: "card", Name: "Card", OwnerID: domain.GroupOwnerID, Class: domain.ClassLiability,
				Type: domain.TypeCreditCard, Currency: "USD", OpeningBalance: dollars(-6_000_00), DueDayOfMonth: 10, MinPayment: dollars(245_00)}},
				Categories: []domain.Category{{ID: "pay", Name: "Pay", Kind: domain.KindIncome}, {ID: "debt", Name: "Debt", Kind: domain.KindExpense}}}
			add := func(id, account, category, payee string, day time.Time, amount money.Money) {
				set.Transactions = append(set.Transactions, domain.Transaction{ID: id, AccountID: account, CategoryID: category, Payee: payee, Desc: payee, Date: day, Amount: amount})
			}
			for m := jan; m <= apr; m++ {
				add(fmt.Sprint("in", m), "chk", "pay", "Work", onDay(2026, m, 1), dollars(5_000_00))
				add(fmt.Sprint("out", m), "chk", "shop", "Shop", onDay(2026, m, 2), dollars(-2_000_00))
				if amount := has.bought[m-1]; amount > 0 {
					add(fmt.Sprint("bought", m), "card", "shop", "Shop", onDay(2026, m, 3), dollars(-amount))
				}
			}
			payee := has.name
			if payee == "" {
				payee = "Interest"
			}
			c := newDebtHome(t, onDay(2026, 1, 1), set)
			for m := jan; m <= apr; m++ {
				pays := 245_00 + has.bought[m-1]
				if has.later {
					pays = 245_00
					if m > jan {
						pays += has.bought[m-2]
					}
				}
				c.pays(m, 10, pays)
			}
			c.on(onDay(2026, 5, 1))
			for i, one := range has.charged {
				c.must(c.app.PutTransaction(domain.Transaction{ID: fmt.Sprint("charge", i), AccountID: "card", CategoryID: "debt", Payee: payee, Desc: payee, Date: onDay(2026, one.month, one.day), Amount: dollars(-one.amount)}))
			}
			c.usual(3_000_00-245_00-has.more, 245_00+has.more)
		})
	}
}
