// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// longDebt is a debt that asks for $400.00 a month through three years, and a ledger by hand of what each period of its budget counts.
type longDebt struct {
	*debtHome
	kind   domain.AccountType
	budget domain.Budget
	days   map[time.Time][2]int64 // what was charged on each day, and what was paid
}

func newLongDebt(t *testing.T, kind domain.AccountType, length []domain.Period) *longDebt {
	c := extraBill(t, func(bill *domain.Recurring) { bill.Amount, bill.NextDue = dollars(-400_00), onDay(2026, 1, 5) })
	account, _ := domain.AccountByID(c.app.Accounts(), "card")
	account.Type, account.Scope, account.OpeningBalance = kind, domain.ScopeShared, dollars(-90_000_00)
	c.must(c.app.PutAccount(account))
	budget := c.app.Budgets()[0]
	budget.EffectiveFrom = onDay(2026, 1, 1)
	budget.Period = length[0]
	c.must(c.app.PutBudget(budget))
	return &longDebt{debtHome: c, kind: kind, budget: budget, days: map[time.Time][2]int64{}}
}

// charge enters interest, or below zero what the bank gives back of it.
func (l *longDebt) charge(m time.Month, day int, amount int64) {
	on := onDay(2026, m, day)
	l.on(on)
	name := []string{"Interest", "Late fee"}[len(l.days)%2]
	l.must(l.app.PutTransaction(domain.Transaction{ID: fmt.Sprint("charge", len(l.days)), AccountID: "card", CategoryID: "debt", Payee: name, Desc: name, Date: on, Amount: dollars(-amount), MoneyBack: amount < 0}))
	was := l.days[on]
	l.days[on] = [2]int64{was[0] + amount, was[1]}
}

func (l *longDebt) pay(m time.Month, day int, amount int64) {
	l.pays(m, day, amount)
	was := l.days[onDay(2026, m, day)]
	l.days[onDay(2026, m, day)] = [2]int64{was[0], was[1] + amount}
}

// check compares every period of the budget with the ledger: it counts what was charged and what was paid, less what the payment
// covers of all that was charged until then and is not covered yet. It returns what is still to be covered.
func (l *longDebt) check() (open int64) {
	l.t.Helper()
	for start := onDay(2026, 1, 1); !start.After(l.now); {
		got, end := l.period("b", start)
		var charged, paid int64
		for day, one := range l.days {
			if !day.Before(start) && day.Before(end) {
				charged, paid = charged+one[0], paid+one[1]
			}
		}
		open += charged
		want := charged + paid
		if paid > 0 {
			covered := min(open, paid)
			want, open = want-covered, open-covered
		}
		if got.gone != want {
			l.t.Errorf("on %s the days from %s to %s count %d, want %d: %d charged and %d paid", l.now.Format(time.DateOnly), start.Format(time.DateOnly), end.Format(time.DateOnly), got.gone, want, charged, paid)
		}
		start = end
	}
	return open
}

// lengths are what a budget counts by. One changes after a year, on the first of February.
var lengths = map[string][]domain.Period{
	"weekly": {domain.PeriodWeekly}, "biweekly": {domain.PeriodBiweekly}, "semimonthly": {domain.PeriodSemimonthly}, "monthly": {domain.PeriodMonthly},
	"quarterly": {domain.PeriodQuarterly}, "yearly": {domain.PeriodYearly}, "weekly after a year": {domain.PeriodMonthly, domain.PeriodWeekly},
}

// begin sets the clock to the first of a month, when the budget can get another rhythm. Saving it writes down what it had until then.
func (l *longDebt) begin(m time.Month, length []domain.Period) {
	l.on(onDay(2026, m, 1))
	if m == 14 && len(length) > 1 {
		budget := l.app.Budgets()[0]
		budget.Period = length[1]
		l.must(l.app.PutBudget(budget))
		if len(l.app.Budgets()[0].PeriodHistory) != 2 {
			l.t.Fatal("the budget did not keep the rhythm it had")
		}
	}
}

// oneView checks that all budgets together have as much in a view of several months until today as in their periods, where those begin and end
// with the months.
func (l *longDebt) oneView(from, until time.Month) {
	l.t.Helper()
	first, end, want := onDay(2026, from, 1), onDay(2026, until, 1), int64(0)
	for start := first; start.Before(end); {
		one, next := l.period("b", start)
		if before, _ := l.period("b", start.AddDate(0, 0, -1)); start.Equal(first) && from > 1 && before == one || next.After(end) {
			return // a period is only partly in view
		}
		want, start = want+one.gone, next
	}
	if _, whole := l.page(first, end.AddDate(0, 0, -1)); whole.gone != want {
		l.t.Errorf("months %d to %d in one view count %d, want %d", from, until-1, whole.gone, want)
	}
}

// Three years of a loan with pauses of up to two years, in which it charges interest and nobody pays. Then it is paid in parts, with more than
// it asks for, or with all that is open. Some charges are given back, before a payment covered them or after it. However late the interest is
// paid, it counts once: every period is right, and all periods together count the cash and what is still to be covered.
func TestInterestCountsOnceHoweverLateItIsPaid(t *testing.T) {
	for name, length := range lengths {
		for seed := range uint64(6) {
			t.Run(fmt.Sprint(name, "/", seed), func(t *testing.T) {
				r := rand.New(rand.NewPCG(seed, 4711))
				l := newLongDebt(t, domain.TypeLoan, length)
				last, pause := int64(0), 0
				for m := time.Month(1); m <= 34; m++ {
					l.begin(m, length)
					if pause--; pause < 0 && r.IntN(5) == 0 {
						pause = 1 + r.IntN(24)
					}
					steps := map[int]func(day int){1 + r.IntN(27): func(day int) { last = 1_00 + r.Int64N(300_00); l.charge(m, day, last) }}
					if last > 0 && r.IntN(6) == 0 {
						steps[28] = func(day int) { l.charge(m, day, -last) } // it is waived
					}
					if pause < 0 {
						steps[1+r.IntN(27)] = func(day int) { l.pay(m, day, []int64{400_00, 400_00, 150_00, 1_200_00}[r.IntN(4)]) }
					}
					for day := 1; day <= 28; day++ {
						if do := steps[day]; do != nil {
							do(day)
						}
					}
				}
				l.on(onDay(2026, 34, 28))
				l.check()
				l.oneView(1, 35)
				l.oneView(9, 35)
				l.pay(35, 2, 20_000_00)
				l.on(onDay(2026, 35, 28))
				if open := l.check(); open != 0 {
					t.Errorf("%d are still to be covered", open)
				}
				if t.Failed() {
					t.Log(l.days)
				}
			})
		}
	}
}

// The same with a card, whose bill of $400.00 is all that is paid of it in the end: what is for purchases is in no budget. Interest and
// fees are charged in every month, also in the pauses, and some are waived later. Purchases are paid months after they were made. Once all
// bills are paid, the budget has them and nothing else, whatever its length, and until then never less than was paid for them.
func TestInterestOnACardCountsOnceHoweverLateItIsPaid(t *testing.T) {
	for name, length := range lengths {
		for seed := range uint64(6) {
			t.Run(fmt.Sprint(name, "/", seed), func(t *testing.T) {
				r := rand.New(rand.NewPCG(seed, 4712))
				l := newLongDebt(t, domain.TypeCreditCard, length)
				var paid, charged, last, bought int64
				counted := func() (sum int64) {
					for _, one := range l.periods("b", onDay(2026, 1, 1)) {
						sum += one.gone
					}
					return sum
				}
				pause := 0
				for m := time.Month(1); m <= 32; m++ {
					l.begin(m, length)
					if pause--; pause < 0 && r.IntN(5) == 0 {
						pause = 1 + r.IntN(20)
					}
					l.on(onDay(2026, m, 2))
					if r.IntN(3) == 0 {
						amount := 1_00 + r.Int64N(200_00)
						l.must(l.app.PutTransaction(domain.Transaction{ID: fmt.Sprint("bought", m), AccountID: "card", CategoryID: "shop", Payee: "Shop", Desc: "Shop", Date: l.now, Amount: dollars(-amount)}))
						bought += amount
					}
					last = 1_00 + r.Int64N(390_00)
					l.charge(m, 3, last)
					charged += last
					if pause < 0 { // all that is late, on any day, with or without the purchases
						all := 400_00*int64(m) - paid
						l.pay(m, 5+r.IntN(20), all)
						if paid += all; r.IntN(2) == 0 && bought > 0 {
							l.pay(m, 25, bought)
							bought = 0
						}
					}
					if r.IntN(6) == 0 {
						l.charge(m, 27, -last) // it is waived
						charged -= last
					}
				}
				l.on(onDay(2026, 32, 28))
				if got := counted(); got < paid || got > paid+charged {
					t.Errorf("the budget has %d, want %d to %d", got, paid, paid+charged)
				}
				l.pay(33, 5, 33*400_00-paid)
				l.on(onDay(2026, 33, 28))
				if got := counted(); got != 33*400_00 {
					t.Errorf("once all is paid the budget has %d, want the bills of %d: %v", got, 33*400_00, l.periods("b", onDay(2026, 1, 1)))
					for d := onDay(2026, 1, 1); !d.After(l.now); d = d.AddDate(0, 0, 1) {
						if one, is := l.days[d]; is {
							t.Log(d.Format(time.DateOnly), one)
						}
					}
				}
			})
		}
	}
}
