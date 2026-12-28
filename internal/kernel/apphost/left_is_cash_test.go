// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/store"
)

// debtMonth writes down what a debt had from January to March.
type debtMonth struct {
	c     *debtHome
	month time.Month
}

// entry is one on a debt. A positive one lowers what is owed.
func (m debtMonth) entry(on, category, name string, amount int64, moneyBack bool) {
	m.c.must(m.c.app.PutTransaction(domain.Transaction{ID: fmt.Sprint(on, name, m.month), AccountID: on, CategoryID: category, Payee: name, Desc: name,
		Date: onDay(2026, m.month, 3), Amount: dollars(amount), MoneyBack: moneyBack}))
}

func (m debtMonth) pay(from, to string, amount int64) {
	m.c.send(from, to, dollars(amount), onDay(2026, m.month, 5))
}

// $5,000.00 come in each month and $2,000.00 are spent in cash. What is left for goals is what the cash has more after a
// month, whatever happens on a debt with a bill of $400.00, as long as no more is paid to it than its bill and what was
// bought. A second card has a bill of $200.00.
func TestWhatIsLeftIsWhatTheCashHasMore(t *testing.T) {
	const card, loan = domain.TypeCreditCard, domain.TypeLoan
	for name, has := range map[string]struct {
		kind   domain.AccountType
		second bool
		month  func(m debtMonth)
		// itself is what the card asks for itself when that is more than its bill, which comes on top then.
		itself int64
	}{
		"a bill on top of what the card asks for itself": {card, false, func(m debtMonth) { m.pay("chk", "debt", 1_000_00) }, 600_00},
		"the same, with interest": {card, false, func(m debtMonth) {
			m.entry("debt", "debt", "Interest", -120_00, false)
			m.pay("chk", "debt", 1_000_00)
		}, 600_00},
		"three of these bills at once, with what the card asks for itself": {card, false, func(m debtMonth) {
			if m.month == time.March {
				m.pay("chk", "debt", 600_00+3*400_00)
			}
		}, 600_00},
		"only the bill": {card, false, func(m debtMonth) { m.pay("chk", "debt", 400_00) }, 0},
		"something bought is taken back": {card, false, func(m debtMonth) {
			m.entry("debt", "shop", "Shop", -300_00, false)
			m.entry("debt", "shop", "Shop return", 50_00, true)
			m.pay("chk", "debt", 650_00)
		}, 0},
		"a fee is given back": {card, false, func(m debtMonth) {
			m.entry("debt", "debt", "Late fee", -35_00, false)
			m.entry("debt", "debt", "Late fee refund", 35_00, true)
			m.pay("chk", "debt", 400_00)
		}, 0},
		"a fee is given back as income": {card, false, func(m debtMonth) {
			m.entry("debt", "debt", "Late fee", -35_00, false)
			m.entry("debt", "debt", "Late fee refund", 35_00, false)
			m.pay("chk", "debt", 400_00)
		}, 0},
		"cash back lowers what is owed": {card, false, func(m debtMonth) {
			m.entry("debt", "shop", "Shop", -300_00, false)
			m.entry("debt", "pay", "Cash back", 35_00, false)
			m.pay("chk", "debt", 665_00)
		}, 0},
		"interest, taxes and insurance of a loan": {loan, false, func(m debtMonth) {
			m.entry("debt", "debt", "Interest", -100_00, false)
			m.entry("debt", "debt", "Property tax", -80_00, false)
			m.entry("debt", "debt", "Insurance", -40_00, false)
			m.pay("chk", "debt", 400_00)
		}, 0},
		"interest of a loan is given back": {loan, false, func(m debtMonth) {
			m.entry("debt", "debt", "Interest", -100_00, false)
			m.entry("debt", "debt", "Interest refund", 100_00, true)
			m.pay("chk", "debt", 400_00)
		}, 0},
		"two months are paid at once": {card, false, func(m debtMonth) {
			if m.month != time.February {
				m.pay("chk", "debt", int64(m.month+1)/2*400_00)
			}
		}, 0},
		"three months are paid at once": {card, false, func(m debtMonth) {
			if m.month == time.March {
				m.pay("chk", "debt", 1_200_00)
			}
		}, 0},
		"the bill is paid with another card, which cash pays back": {card, true, func(m debtMonth) {
			m.pay("second", "debt", 400_00)
			m.pay("chk", "second", 600_00)
		}, 0},
		"and something was bought with that card": {card, true, func(m debtMonth) {
			m.pay("second", "debt", 400_00)
			m.entry("second", "shop", "Shop", -100_00, false)
			m.pay("chk", "second", 700_00)
		}, 0},
		"a balance is moved between cards, with a fee": {card, true, func(m debtMonth) {
			m.pay("chk", "debt", 400_00)
			m.pay("chk", "second", 200_00)
			if m.month == time.March {
				m.pay("second", "debt", 1_000_00)
				m.entry("second", "debt", "Balance transfer fee", -30_00, false)
			}
		}, 0},
		"the bill is paid with another card": {card, true, func(m debtMonth) {
			m.pay("second", "debt", 400_00)
			m.pay("chk", "second", 200_00)
		}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			debtOf := func(id string, bill int64) (domain.Account, domain.Recurring) {
				item := monthlyBill("bill of "+id, bill, onDay(2026, 1, 5))
				item.PaysAccountID, item.CategoryID = id, "debt"
				return domain.Account{ID: id, Name: id, OwnerID: domain.GroupOwnerID, Class: domain.ClassLiability, Type: has.kind, Currency: "USD",
					OpeningBalance: dollars(-6_000_00), DueDayOfMonth: 5, MinPayment: dollars(bill)}, item
			}
			debt, bill := debtOf("debt", 400_00)
			if has.itself > 0 {
				debt.MinPayment = dollars(has.itself)
			}
			set := store.Dataset{Accounts: []domain.Account{checkingOf(), debt}, Recurring: []domain.Recurring{bill},
				Categories: []domain.Category{{ID: "pay", Name: "Pay", Kind: domain.KindIncome}, {ID: "debt", Name: "Debt", Kind: domain.KindExpense}}}
			if has.second {
				debt, bill = debtOf("second", 200_00)
				set.Accounts, set.Recurring = append(set.Accounts, debt), append(set.Recurring, bill)
			}
			for m := time.January; m <= time.March; m++ {
				set.Transactions = append(set.Transactions,
					domain.Transaction{ID: "in" + m.String(), AccountID: "chk", CategoryID: "pay", Date: onDay(2026, m, 1), Amount: dollars(5_000_00), Payee: "Work"},
					domain.Transaction{ID: "out" + m.String(), AccountID: "chk", CategoryID: "shop", Date: onDay(2026, m, 2), Amount: dollars(-2_000_00), Payee: "Shop"})
			}
			c := newDebtHome(t, onDay(2026, 1, 1), set)
			for m := time.January; m <= time.March; m++ {
				has.month(debtMonth{c.on(onDay(2026, m, 28)), m})
			}
			c.on(onDay(2026, 4, 1))
			more := (c.home().Spendable.Cash.Amount.Amount - 20_000_00) / 3
			book, err := kernel.Query(t.Context(), c.h.Kernel, func(r kernel.Reader) (saving.Book, error) { return saving.Read(r, c.now) })
			c.must(err)
			if book.Left == nil || book.Left.Amount != more {
				t.Errorf("%v is left for goals, and the cash has %v more after a month", book.Left, dollars(more))
			}
		})
	}
}
