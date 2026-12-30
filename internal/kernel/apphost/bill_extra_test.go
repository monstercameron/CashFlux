// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// extraBill is a household whose card asks for $400.00 on the 5th by itself, beside a bill of $100.00 for the card on the 20th.
func extraBill(t *testing.T, change func(bill *domain.Recurring)) *debtHome {
	card := domain.Account{ID: "card", Name: "Card", OwnerID: domain.GroupOwnerID, Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD",
		OpeningBalance: dollars(-9_000_00), DueDayOfMonth: 5, MinPayment: dollars(400_00)}
	bill := monthlyBill("extra", 100_00, onDay(2026, 1, 20))
	bill.PaysAccountID, bill.CategoryID = "card", "debt"
	if change != nil {
		change(&bill)
	}
	set := store.Dataset{Accounts: []domain.Account{checkingOf(), card}, Recurring: []domain.Recurring{bill}, Categories: []domain.Category{{ID: "debt", Name: "Debt", Kind: domain.KindExpense}},
		Budgets: []domain.Budget{{ID: "b", Name: "Debt", CategoryID: "debt", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: dollars(1_000_00)}}}
	set.Settings.BaseCurrency, set.Settings.FXRates = "USD", map[string]money.Rate{"EUR": rateOfText(t, "1.25")}
	return newDebtHome(t, onDay(2026, 1, 1), set)
}

// A bill that is clearly smaller than what the card itself asks for is something extra, so January asks for $500.00. Only what is
// paid beyond the $400.00, or what the due date of the bill got, is the bill in its budget. bills is what Bills asks for until
// the end of the month, and Home takes the same off what can be spent.
func TestASmallExtraBillOfACardCountsOnce(t *testing.T) {
	own := func(c *debtHome) { c.pays(1, 5, 400_00) }
	marks := func(c *debtHome) {
		_, err := c.h.Recurring.MarkPaid(t.Context(), "recurring:extra", onDay(2026, 1, 20))
		c.must(err)
	}
	for name, has := range map[string]struct {
		bill  func(bill *domain.Recurring)
		does  func(c *debtHome)
		now   time.Time
		want  []goneDue
		bills int64
	}{
		"nothing is paid":                  {does: func(*debtHome) {}, now: onDay(2026, 1, 2), want: []goneDue{{0, 100_00}}, bills: 500_00},
		"only what the card asks for":      {does: own, now: onDay(2026, 1, 10), want: []goneDue{{0, 100_00}}, bills: 100_00},
		"a part of what the card asks for": {does: func(c *debtHome) { c.pays(1, 5, 250_00) }, now: onDay(2026, 1, 5), want: []goneDue{{0, 100_00}}, bills: 250_00},
		"both, each on its day":            {does: func(c *debtHome) { own(c); c.pays(1, 20, 100_00) }, now: onDay(2026, 1, 25), want: []goneDue{{100_00, 0}}},
		"both at once":                     {does: func(c *debtHome) { c.pays(1, 5, 500_00) }, now: onDay(2026, 1, 10), want: []goneDue{{100_00, 0}}},
		"half of the extra with it":        {does: func(c *debtHome) { c.pays(1, 5, 450_00) }, now: onDay(2026, 1, 10), want: []goneDue{{50_00, 50_00}}, bills: 50_00},
		"and more, for purchases":          {does: func(c *debtHome) { c.pays(1, 5, 900_00) }, now: onDay(2026, 1, 10), want: []goneDue{{100_00, 0}}},
		"the extra is late by a month":     {does: func(c *debtHome) { own(c); c.pays(2, 5, 500_00); c.pays(2, 20, 100_00) }, now: onDay(2026, 2, 25), want: []goneDue{{0, 0}, {200_00, 0}}},
		"the extra is due before":          {bill: func(bill *domain.Recurring) { bill.NextDue = onDay(2026, 1, 2) }, does: func(c *debtHome) { c.pays(1, 2, 400_00) }, now: onDay(2026, 1, 3), want: []goneDue{{100_00, 0}}, bills: 100_00},
		"the extra is due the same day":    {bill: func(bill *domain.Recurring) { bill.NextDue = onDay(2026, 1, 5) }, does: func(c *debtHome) { c.pays(1, 4, 400_00) }, now: onDay(2026, 1, 4), want: []goneDue{{0, 100_00}}, bills: 100_00},
		"80 euros are the $100.00":         {bill: func(bill *domain.Recurring) { bill.Amount = money.New(-80_00, "EUR") }, does: own, now: onDay(2026, 1, 10), want: []goneDue{{0, 100_00}}, bills: 100_00},
		// There is no other money that can have paid it, so somebody who marks it says that it is a part of the $400.00.
		"it is marked as paid, as a part of the payment": {does: func(c *debtHome) { own(c); marks(c.on(onDay(2026, 1, 8))) }, now: onDay(2026, 1, 10), want: []goneDue{{100_00, 0}}},
		// Marked on the day of a payment it was paid with that one, so the card itself got $300.00.
		"it is marked on the day of the payment":   {does: func(c *debtHome) { own(c); marks(c) }, now: onDay(2026, 1, 10), want: []goneDue{{100_00, 0}}, bills: 100_00},
		"and in a month in which nothing was paid": {does: marks, now: onDay(2026, 1, 10), want: []goneDue{{0, 0}}, bills: 400_00},
		"it was skipped": {does: func(c *debtHome) {
			own(c)
			_, err := c.h.Recurring.Skip(t.Context(), "extra", onDay(2026, 1, 20))
			c.must(err)
		}, now: onDay(2026, 1, 10), want: []goneDue{{0, 0}}},
		"it was added in March": {bill: func(bill *domain.Recurring) { bill.NextDue = onDay(2026, 3, 20) }, does: func(c *debtHome) { own(c); c.pays(2, 5, 400_00); c.pays(3, 5, 400_00) },
			now: onDay(2026, 3, 10), want: []goneDue{{0, 0}, {0, 0}, {0, 100_00}}, bills: 100_00},
		"it comes every three months": {bill: func(bill *domain.Recurring) { bill.Cadence = domain.CadenceQuarterly }, does: own, now: onDay(2026, 1, 10), want: []goneDue{{0, 100_00}}, bills: 100_00},
		// A subscription that the card pays is spending, and no payment on the card pays it.
		"it is charged to the card": {bill: func(bill *domain.Recurring) { bill.AccountID, bill.PaysAccountID, bill.Label = "card", "", "Music" }, does: own, now: onDay(2026, 1, 10),
			want: []goneDue{{0, 100_00}}},
		"it pays no debt": {bill: func(bill *domain.Recurring) { bill.PaysAccountID, bill.PaysNoDebt = "", true }, does: own, now: onDay(2026, 1, 10), want: []goneDue{{0, 100_00}}, bills: 100_00},
	} {
		for _, interest := range []int64{0, 120_00} {
			t.Run(fmt.Sprintf("%s, %d of interest", name, interest), func(t *testing.T) {
				c, want := extraBill(t, has.bill), slices.Clone(has.want)
				has.does(c)
				c.on(has.now)
				if interest > 0 { // the payment of the card itself covers it: it is spent, and the bill counts as before
					c.must(c.app.PutTransaction(domain.Transaction{ID: "interest", AccountID: "card", CategoryID: "debt", Payee: "Interest", Desc: "Interest", Date: onDay(2026, 1, 1), Amount: dollars(-interest)}))
					want[0].gone += interest
				}
				if got := c.periods("b", onDay(2026, 1, 1)); !slices.Equal(got, want) {
					t.Errorf("the months count %v, want %v, and Bills has %s", got, want, c.show(c.dues(onDay(2026, has.now.Month()+1, 0))))
				}
				now := want[len(want)-1]
				first := onDay(2026, has.now.Month(), 1)
				if line, whole := c.page(first, first.AddDate(0, 1, -1)); line != now || whole != now {
					t.Errorf("Budgets counts %v and all together %v, want %v", line, whole, now)
				}
				if got := c.home().Spendable.BillsTotal.Amount; got != has.bills {
					t.Errorf("Home takes %d off for bills, want %d", got, has.bills)
				}
			})
		}
	}
}

// The app books a bill of $400.00 on the 5th of each month. $400.00 that somebody sends before are something else, for Bills and
// for the budget, on the days before the app books it and after them.
func TestABillThatTheAppIsGoingToBookIsNotPaidYet(t *testing.T) {
	c := extraBill(t, func(bill *domain.Recurring) {
		bill.Amount, bill.NextDue, bill.Autopost = dollars(-400_00), onDay(2026, 1, 5), true
	})
	counts := func(when string, want ...goneDue) {
		t.Helper()
		if got := c.periods("b", onDay(2026, 1, 1)); !slices.Equal(got, want) {
			t.Errorf("%s the months count %v, want %v", when, got, want)
		}
	}
	books := func(day time.Time) {
		t.Helper()
		_, err := c.on(day).h.Recurring.PostDue(t.Context())
		c.must(err)
	}
	c.pays(1, 3, 400_00)
	counts("before the app books January,", goneDue{0, 400_00})
	books(onDay(2026, 1, 5))
	counts("once it is booked,", goneDue{400_00, 0})
	c.pays(1, 30, 400_00)
	counts("with one more payment,", goneDue{400_00, 0})
	c.on(onDay(2026, 2, 2))
	counts("before the app books February,", goneDue{400_00, 0}, goneDue{0, 400_00})
	books(onDay(2026, 2, 5))
	counts("once that is booked,", goneDue{400_00, 0}, goneDue{400_00, 0})
}

// By the week the interest, the extra bill and the payment of the card itself lie in three periods. $120.00 and $100.00 count, each
// in its own, and nothing of the interest waits for the bill, which comes before the payment that covers it.
func TestTheInterestDoesNotWaitForTheExtraBill(t *testing.T) {
	c := extraBill(t, func(bill *domain.Recurring) { bill.NextDue = onDay(2026, 1, 12) })
	card, _ := domain.AccountByID(c.app.Accounts(), "card")
	card.DueDayOfMonth, card.Scope = 26, domain.ScopeShared
	c.must(c.app.PutAccount(card))
	budget := c.app.Budgets()[0]
	budget.Period = domain.PeriodWeekly
	c.must(c.app.PutBudget(budget))
	c.charges(1, "debt", "Interest", 120_00)
	c.pays(1, 12, 100_00)
	c.pays(1, 26, 400_00)
	c.on(onDay(2026, 1, 30))
	var counted []int64
	for _, week := range c.periods("b", onDay(2026, 1, 1)) {
		if week != (goneDue{}) {
			counted = append(counted, week.gone, week.due)
		}
	}
	if want := []int64{120_00, 0, 100_00, 0}; !slices.Equal(counted, want) {
		t.Errorf("the weeks count %v, want %v", counted, want)
	}
}

// Only what the card asks for in a month covers the interest of that month, however long the periods of a budget are. By hand, with
// $400.00 for the card itself and $100.00 on top: $700.00 of interest in January leave $300.00 that the bills cover, so the one of $100.00
// counts nothing. In a week or two that begin in December the payment of December covers none of it, and two charges of $350.00 in two
// weeks are together as much.
func TestInterestIsCoveredByThePaymentOfItsMonth(t *testing.T) {
	for name, charges := range map[string]map[int]int64{"at once": {2: 700_00}, "in two weeks": {2: 350_00, 10: 350_00}} {
		for _, period := range []domain.Period{domain.PeriodWeekly, domain.PeriodBiweekly, domain.PeriodSemimonthly, domain.PeriodMonthly, domain.PeriodQuarterly} {
			t.Run(fmt.Sprint(name, ", ", period), func(t *testing.T) {
				c := extraBill(t, func(bill *domain.Recurring) { bill.NextDue = onDay(2026, 1, 26) })
				budget := c.app.Budgets()[0]
				budget.Period = period
				c.must(c.app.PutBudget(budget))
				for day, amount := range charges {
					c.on(onDay(2026, 1, 28))
					c.must(c.app.PutTransaction(domain.Transaction{ID: fmt.Sprint("interest", day), AccountID: "card", CategoryID: "debt", Payee: "Interest", Desc: "Interest", Date: onDay(2026, 1, day), Amount: dollars(-amount)}))
				}
				c.pays(1, 5, 400_00)
				c.pays(1, 26, 100_00)
				c.on(onDay(2026, 1, 28))
				counted := int64(0)
				for _, one := range c.periods("b", onDay(2026, 1, 1)) {
					counted += one.gone
				}
				if counted != 700_00 {
					t.Errorf("January counts %d, want the $700.00 of interest: %v", counted, c.periods("b", onDay(2026, 1, 1)))
				}
			})
		}
	}
}
