// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/store"
)

// $5,000.00 come in each month, $2,000.00 are spent in a shop, and a debt has a bill of $400.00. $120.00 of interest are
// entered on the debt, which is spending, and the payment covers it, also when more is paid than the bill. No goal pays the debt off. So what leaves the household
// for the debt is $400.00 a month, and not $520.00: with $280.00 of the bill beside the interest, $2,600.00 are left for goals,
// the everyday spending beside the bill is $2,000.00, and $100.00 are left in a budget of $500.00 for the debt. A late fee on a
// card is like the interest, also when $300.00 of the shopping are bought with the card and paid beside its bill.
func TestTheInterestOfADebtIsPaidWithItsBill(t *testing.T) {
	for name, has := range map[string]struct {
		kind domain.AccountType
		pays int64 // in a usual month
		// charge is what the entry of the bank says, and bought what is bought with the debt each month.
		charge string
		bought int64
	}{
		"card":                         {domain.TypeCreditCard, 400_00, "Interest", 0},
		"loan":                         {domain.TypeLoan, 400_00, "Interest", 0},
		"card, more than the bill":     {domain.TypeCreditCard, 600_00, "Interest", 0},
		"loan, more than the bill":     {domain.TypeLoan, 600_00, "Interest", 0},
		"late fee":                     {domain.TypeCreditCard, 400_00, "Late fee", 0},
		"late fee, more than the bill": {domain.TypeCreditCard, 600_00, "Late fee", 0},
		"late fee on a card that buys": {domain.TypeCreditCard, 700_00, "Late fee", 300_00},
		"interest on a card that buys": {domain.TypeCreditCard, 700_00, "Interest", 300_00},
	} {
		t.Run(name, func(t *testing.T) {
			debt := domain.Account{ID: "debt", Name: "Debt", OwnerID: domain.GroupOwnerID, Class: domain.ClassLiability, Type: has.kind, Currency: "USD",
				OpeningBalance: dollars(-6_000_00), InterestRateAPR: aprOf(24), DueDayOfMonth: 5, MinPayment: dollars(400_00)}
			bill := monthlyBill("bill", 400_00, onDay(2026, 1, 5))
			bill.PaysAccountID, bill.CategoryID = "debt", "debt"
			set := store.Dataset{Accounts: []domain.Account{checkingOf(), debt},
				Categories: []domain.Category{{ID: "pay", Name: "Pay", Kind: domain.KindIncome}, {ID: "debt", Name: "Debt", Kind: domain.KindExpense}},
				Recurring:  []domain.Recurring{bill, {ID: "work", Label: "Work", Amount: dollars(5_000_00), Cadence: domain.CadenceMonthly, NextDue: onDay(2026, 1, 1), AccountID: "chk", CategoryID: "pay"}},
				Budgets:    []domain.Budget{{ID: "debt", Name: "Debt", CategoryID: "debt", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: dollars(500_00)}}}
			for m := time.January; m <= time.April; m++ {
				set.Transactions = append(set.Transactions,
					domain.Transaction{ID: "in" + m.String(), AccountID: "chk", CategoryID: "pay", Date: onDay(2026, m, 1), Amount: dollars(5_000_00), Payee: "Work"},
					domain.Transaction{ID: "out" + m.String(), AccountID: "chk", CategoryID: "shop", Date: onDay(2026, m, 2), Amount: dollars(-2_000_00 + has.bought), Payee: "Shop"},
					domain.Transaction{ID: "interest" + m.String(), AccountID: "debt", CategoryID: "debt", Date: onDay(2026, m, 3), Amount: dollars(-120_00), Payee: has.charge})
				if has.bought > 0 {
					set.Transactions = append(set.Transactions, domain.Transaction{ID: "bought" + m.String(), AccountID: "debt", CategoryID: "shop", Date: onDay(2026, m, 2), Amount: dollars(-has.bought), Payee: "Shop"})
				}
			}
			c := newDebtHome(t, onDay(2026, 1, 1), set)
			for m := time.January; m <= time.March; m++ {
				c.on(onDay(2026, m, 5))
				c.send("chk", "debt", dollars(has.pays), onDay(2026, m, 5))
			}
			cash := 20_000_00 + 4*(3_000_00+has.bought) - 3*has.pays
			c.on(onDay(2026, 4, 4)).leavesOnce("before the payment", cash, 400_00)
			c.on(onDay(2026, 4, 5)).send("chk", "debt", dollars(100_00), onDay(2026, 4, 5))
			c.leavesOnce("once a part is paid", cash-100_00, 300_00)
			c.on(onDay(2026, 4, 6)).send("chk", "debt", dollars(300_00), onDay(2026, 4, 6))
			c.leavesOnce("once it is paid", cash-400_00, 0)
		})
	}
}

// leavesOnce checks every figure about what is left, with what is in the cash and what the bill still asks for.
func (c *debtHome) leavesOnce(when string, cash, due int64) {
	c.t.Helper()
	book, err := kernel.Query(c.t.Context(), c.h.Kernel, func(r kernel.Reader) (saving.Book, error) { return saving.Read(r, c.now) })
	c.must(err)
	everyday, err := book.Everyday()
	c.must(err)
	if book.Left == nil || book.Left.Amount != 2_600_00 || everyday == nil || everyday.Amount != 2_000_00 {
		c.t.Errorf("%s %v is left for goals and the everyday spending is %v", when, book.Left, everyday)
	}
	if spend := c.home().Spendable; spend.Left.Amount.Amount != cash-due || spend.Bills.Amount.Amount != due {
		c.t.Errorf("%s you can spend %v and the bills are %v, want %d and %d", when, spend.Left.Amount, spend.Bills.Amount, cash-due, due)
	}
	ahead, err := c.h.Planning.Cash(c.t.Context(), 30)
	c.must(err)
	if ahead.WithEveryday == nil || ahead.End.Amount-ahead.WithEveryday.Amount < 1_950_00 || ahead.End.Amount-ahead.WithEveryday.Amount > 2_050_00 {
		c.t.Errorf("%s the forecast ends with %v, and with %v after the everyday spending", when, ahead.End, ahead.WithEveryday)
	}
	page, err := c.h.Budgets.Page(c.t.Context(), budgets.View{})
	c.must(err)
	line := page.Budgets[0]
	if gone := line.Spent.Amount + line.PaidByTransfer.Amount + line.BillsDue.Amount.Amount; gone != 400_00 || line.Free.Amount != 100_00 {
		c.t.Errorf("%s $400.00 leave the budget, not %d: %v spent, %v by transfer, %v to pay, %v free", when, gone, line.Spent, line.PaidByTransfer, line.BillsDue.Amount, line.Free)
	}
	if due == 400_00 && (len(line.Bills) != 1 || line.Bills[0].Amount.Amount != 280_00 || line.Bills[0].Interest.Amount != 120_00) {
		c.t.Errorf("%s the bill is to say why it counts less: %+v", when, line.Bills)
	}
	if whole := page.Whole; whole == nil || whole.Spent.Amount.Amount+whole.PaidByTransfer.Amount+whole.Bills.Amount.Amount != 400_00 {
		c.t.Errorf("%s all budgets together: %+v", when, whole)
	}
}
