// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// extraOnLoan is extraBill with a loan instead of the card. All that is paid on a loan is in the budget of its bill.
func extraOnLoan(t *testing.T, change func(bill *domain.Recurring)) *debtHome {
	c := extraBill(t, change)
	loan, _ := domain.AccountByID(c.app.Accounts(), "card")
	loan.Type, loan.Scope = domain.TypeLoan, domain.ScopeShared
	c.must(c.app.PutAccount(loan))
	return c
}

// A loan asks for $400.00 on the 5th, and a bill of $100.00 comes on top. Its interest, a fee, taxes and insurance are spent when they
// are charged, and the payment of the loan contains them. So a budget has the larger of what was charged and what was paid, and never both
// together. want are the months without any charges, with $120.00 and with $450.00, which is more than the loan asks for itself.
func TestWhatALoanChargesCountsOnceBesideAnExtraBill(t *testing.T) {
	early := func(bill *domain.Recurring) { bill.NextDue = onDay(2026, 1, 2) }
	now := onDay(2026, 1, 22)
	for name, has := range map[string]struct {
		bill func(bill *domain.Recurring)
		does func(c *debtHome)
		now  time.Time
		want [3][]goneDue
	}{
		"nothing is paid":            {does: func(*debtHome) {}, now: now, want: [3][]goneDue{{{0, 100_00}}, {{120_00, 100_00}}, {{450_00, 50_00}}}},
		"what the loan asks for":     {does: func(c *debtHome) { c.pays(1, 5, 400_00) }, now: now, want: [3][]goneDue{{{400_00, 100_00}}, {{400_00, 100_00}}, {{450_00, 50_00}}}},
		"a part of it":               {does: func(c *debtHome) { c.pays(1, 5, 250_00) }, now: now, want: [3][]goneDue{{{250_00, 100_00}}, {{250_00, 100_00}}, {{450_00, 50_00}}}},
		"less than was charged":      {does: func(c *debtHome) { c.pays(1, 5, 50_00) }, now: now, want: [3][]goneDue{{{50_00, 100_00}}, {{120_00, 100_00}}, {{450_00, 50_00}}}},
		"both, each on its day":      {does: func(c *debtHome) { c.pays(1, 5, 400_00); c.pays(1, 20, 100_00) }, now: now, want: [3][]goneDue{{{500_00, 0}}, {{500_00, 0}}, {{500_00, 0}}}},
		"both at once":               {does: func(c *debtHome) { c.pays(1, 5, 500_00) }, now: now, want: [3][]goneDue{{{500_00, 0}}, {{500_00, 0}}, {{500_00, 0}}}},
		"and more, to be done early": {does: func(c *debtHome) { c.pays(1, 5, 1_000_00) }, now: now, want: [3][]goneDue{{{1_000_00, 0}}, {{1_000_00, 0}}, {{1_000_00, 0}}}},
		"the extra bill comes first, and the loan is not paid yet": {bill: early, does: func(c *debtHome) { c.pays(1, 2, 100_00) }, now: onDay(2026, 1, 3),
			want: [3][]goneDue{{{100_00, 0}}, {{220_00, 0}}, {{500_00, 0}}}},
		"the extra bill comes first, and both are paid": {bill: early, does: func(c *debtHome) { c.pays(1, 2, 100_00); c.pays(1, 5, 400_00) }, now: now,
			want: [3][]goneDue{{{500_00, 0}}, {{500_00, 0}}, {{500_00, 0}}}},
		"all of it is a month late": {does: func(c *debtHome) { c.pays(2, 5, 900_00); c.pays(2, 20, 100_00) }, now: onDay(2026, 2, 22),
			want: [3][]goneDue{{{0, 0}, {1_000_00, 0}}, {{120_00, 0}, {880_00, 0}}, {{450_00, 0}, {550_00, 0}}}},
	} {
		for i, charged := range [][]int64{nil, {70_00, 10_00, 25_00, 15_00}, {300_00, 50_00, 60_00, 40_00}} {
			t.Run(fmt.Sprintf("%s, charges %v", name, charged), func(t *testing.T) {
				c := extraOnLoan(t, has.bill)
				for at, amount := range charged {
					c.charges(1, "debt", []string{"Interest", "Late fee", "Property tax", "Home insurance"}[at], amount)
				}
				has.does(c)
				c.on(has.now)
				if got := c.periods("b", onDay(2026, 1, 1)); !slices.Equal(got, has.want[i]) {
					t.Errorf("the months count %v, want %v, and Bills has %s", got, has.want[i], c.show(c.dues(onDay(2026, has.now.Month()+1, 0))))
				}
				want, first := has.want[i][len(has.want[i])-1], onDay(2026, has.now.Month(), 1)
				if line, whole := c.page(first, first.AddDate(0, 1, -1)); line != want || whole != want {
					t.Errorf("Budgets counts %v and all together %v, want %v", line, whole, want)
				}
			})
		}
	}
}

// A view of several months counts what its months count. $120.00 are charged in each of them and $500.00 paid until March, so the $120.00 of
// April still wait for their payment: together $1,620.00, and with April's extra bill $100.00 to pay. The payments of the months
// before do not give back what is charged after them.
func TestAViewOfSeveralMonthsCountsWhatItsMonthsCount(t *testing.T) {
	c := extraOnLoan(t, nil)
	for m := time.January; m <= time.April; m++ {
		c.charges(m, "debt", "Interest", 120_00)
		if m < time.April {
			c.pays(m, 5, 400_00)
			c.pays(m, 20, 100_00)
		}
	}
	c.on(onDay(2026, 4, 22))
	want := []goneDue{{500_00, 0}, {500_00, 0}, {500_00, 0}, {120_00, 100_00}}
	if got := c.periods("b", onDay(2026, 1, 1)); !slices.Equal(got, want) {
		t.Errorf("the months count %v, want %v", got, want)
	}
	for _, until := range []time.Time{onDay(2026, 4, 30), onDay(2026, 12, 31)} {
		if _, whole := c.page(onDay(2026, 1, 1), until); whole.gone != 1_620_00 {
			t.Errorf("until %s all budgets together count %v, want 162000 gone", until.Format(time.DateOnly), whole)
		}
	}
}
