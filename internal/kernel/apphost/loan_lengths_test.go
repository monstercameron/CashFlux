// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// Five months of a loan with one or two extra bills, in either currency, that is paid in parts, late, ahead, or with more than it asks
// for, and that charges anything from nothing to more than its payment, on any day. In a budget of whatever length the periods up to a
// day never count less than the cash that went out until then, and no more than that with the charges. Once the loan got more than
// both together, they count the cash.
func TestEveryLengthOfABudgetCountsTheCashThatALoanGot(t *testing.T) {
	lengths := []domain.Period{domain.PeriodWeekly, domain.PeriodBiweekly, domain.PeriodSemimonthly, domain.PeriodMonthly, domain.PeriodQuarterly}
	for seed := range uint64(60) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			r := rand.New(rand.NewPCG(seed, 77))
			c := extraOnLoan(t, func(bill *domain.Recurring) { bill.NextDue = onDay(2026, 1, 1+r.IntN(28)) })
			if r.IntN(2) == 0 {
				second := monthlyBill("second", 60_00, onDay(2026, 1, 1+r.IntN(28)))
				second.PaysAccountID, second.CategoryID = "card", "debt"
				c.must(c.app.PutRecurring(second))
			}
			budget := c.app.Budgets()[0]
			budget.Period = lengths[seed%5]
			c.must(c.app.PutBudget(budget))
			var sent, charged int64
			check := func(least, most int64) {
				t.Helper()
				var counted int64
				got := c.periods("b", onDay(2026, 1, 1))
				for _, one := range got {
					counted += one.gone
				}
				if counted < least || counted > most {
					t.Errorf("on %s the %s budget counts %d, want %d to %d: %v", c.now.Format(time.DateOnly), budget.Period, counted, least, most, got)
				}
			}
			charges := func(m time.Month, day int, amount int64) {
				charged += amount
				t.Logf("%s %d: %d charged", m, day, amount)
				c.on(onDay(2026, m, day))
				c.must(c.app.PutTransaction(domain.Transaction{ID: fmt.Sprint("charge", m), AccountID: "card", CategoryID: "debt", Payee: "Interest", Desc: "Interest", Date: c.now, Amount: dollars(-amount)}))
			}
			pays := func(m time.Month, day int, amount int64) {
				sent += amount
				t.Logf("%s %d: %d paid", m, day, amount)
				c.pays(m, day, amount)
			}
			for m := time.January; m <= time.May; m++ {
				var days [28]func(day int)
				if r.IntN(4) > 0 {
					amount := []int64{120_00, 390_00, 700_00}[r.IntN(3)]
					days[r.IntN(28)] = func(day int) { charges(m, day, amount) }
				}
				for range r.IntN(4) {
					amount := []int64{400_00, 100_00, 500_00, 60_00, 250_00, 800_00}[r.IntN(6)]
					days[r.IntN(28)] = func(day int) { pays(m, day, amount) }
				}
				for i, do := range days {
					if do != nil {
						do(i + 1)
					}
				}
				c.on(onDay(2026, m, 28))
				check(sent, sent+charged)
			}
			pays(6, 20, 20_000_00) // interest waits for its payment for half a year: see waitsFor in budgeting
			check(sent, sent)
		})
	}
}
