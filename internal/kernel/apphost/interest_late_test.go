// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
)

// What is carried from month to month, worked out by hand. The debt has a bill of $400.00 on the 5th of each month. want are the months
// that count anything, and still is what the bills of all months still ask for in the budget of the last one.
func TestWhatIsCarriedFromMonthToMonthCountsOnce(t *testing.T) {
	const loan, card = domain.TypeLoan, domain.TypeCreditCard
	bought := func(l *longDebt, m time.Month, amount int64) {
		l.on(onDay(2026, m, 4))
		l.must(l.app.PutTransaction(domain.Transaction{ID: fmt.Sprint("bought", m), AccountID: "card", CategoryID: "shop", Payee: "Shop", Desc: "Shop", Date: l.now, Amount: dollars(-amount)}))
	}
	for name, has := range map[string]struct {
		kinds []domain.AccountType
		does  func(l *longDebt)
		until time.Month
		want  map[int]goneDue
	}{
		"a pause of 30 months, and then all at once": {[]domain.AccountType{loan, card}, func(l *longDebt) {
			for m := time.Month(1); m <= 31; m++ {
				l.charge(m, 3, 100_00)
			}
			l.pay(31, 5, 31*400_00)
		}, 31, func() map[int]goneDue {
			months := map[int]goneDue{31: {31*400_00 - 30*100_00, 0}}
			for m := 1; m <= 30; m++ {
				months[m] = goneDue{100_00, 0}
			}
			return months
		}()},
		"a part is paid, and the rest a month later": {[]domain.AccountType{loan, card}, func(l *longDebt) {
			l.charge(1, 3, 100_00)
			l.pay(1, 5, 250_00)
			l.pay(2, 2, 150_00)
			l.pay(2, 5, 400_00)
		}, 2, map[int]goneDue{1: {250_00, 0}, 2: {550_00, 0}}},
		"a part of the interest is paid, and the rest two years later": {[]domain.AccountType{loan, card}, func(l *longDebt) {
			l.charge(1, 3, 300_00)
			l.pay(1, 5, 100_00)
			l.pay(25, 5, 24*400_00+300_00)
		}, 25, map[int]goneDue{1: {300_00, 0}, 25: {24*400_00 + 100_00, 0}}},
		"a fee is waived before it is paid": {[]domain.AccountType{loan, card}, func(l *longDebt) {
			l.charge(1, 6, 50_00)
			l.charge(2, 2, -50_00)
			l.pay(2, 5, 800_00)
		}, 2, map[int]goneDue{1: {50_00, 0}, 2: {750_00, 0}}},
		"a fee is waived a year after it was paid": {[]domain.AccountType{loan, card}, func(l *longDebt) {
			l.charge(1, 3, 50_00)
			for m := time.Month(1); m <= 12; m++ {
				l.pay(m, 5, 400_00)
			}
			l.charge(13, 10, -50_00)
			l.pay(14, 5, 800_00)
		}, 14, func() map[int]goneDue {
			months := map[int]goneDue{13: {-50_00, 0}, 14: {850_00, 0}}
			for m := 1; m <= 12; m++ {
				months[m] = goneDue{400_00, 0}
			}
			return months
		}()},
		"purchases are paid nine months later, and cover no interest": {[]domain.AccountType{card}, func(l *longDebt) {
			bought(l, 1, 300_00)
			l.pay(1, 5, 400_00)
			l.charge(2, 6, 100_00)
			l.pay(10, 6, 300_00+9*400_00)
		}, 10, map[int]goneDue{1: {400_00, 0}, 2: {100_00, 0}, 10: {3_500_00, 0}}},
		"money for no purchase covers the interest that is more than the bills": {[]domain.AccountType{card}, func(l *longDebt) {
			l.charge(1, 3, 600_00)
			l.pay(1, 5, 600_00)
			l.pay(2, 5, 400_00)
		}, 2, map[int]goneDue{1: {600_00, 0}, 2: {400_00, 0}}},
		"a loan gets more than it asks for": {[]domain.AccountType{loan}, func(l *longDebt) {
			l.charge(1, 3, 100_00)
			l.pay(1, 5, 1_000_00)
			l.pay(2, 5, 400_00)
		}, 2, map[int]goneDue{1: {1_000_00, 0}, 2: {400_00, 0}}},
		"a loan is paid off early": {[]domain.AccountType{loan}, func(l *longDebt) {
			l.charge(1, 3, 100_00)
			l.pay(1, 5, 400_00)
			l.charge(2, 3, 80_00)
			l.pay(2, 5, 90_000_00-400_00+100_00+80_00)
			l.on(onDay(2026, 4, 28))
		}, 4, map[int]goneDue{1: {400_00, 0}, 2: {90_000_00 - 400_00 + 100_00 + 80_00, 0}}},
	} {
		for _, kind := range has.kinds {
			t.Run(fmt.Sprintf("%s, %s", name, kind), func(t *testing.T) {
				l := newLongDebt(t, kind, []domain.Period{domain.PeriodMonthly})
				has.does(l)
				l.on(onDay(2026, has.until, 28))
				got := map[int]goneDue{}
				for i, one := range l.periods("b", onDay(2026, 1, 1)) {
					if one != (goneDue{}) {
						got[i+1] = one
					}
				}
				if !maps.Equal(got, has.want) {
					t.Errorf("the months count %v, want %v", got, has.want)
				}
			})
		}
	}
}

// Nobody paid a card with an extra bill for 20 months. Then the app books the payment of the third one: it is dealt with, and the first two are
// still to be paid. Each of the others can be paid the same way, and the budget has all of them then, each once.
func TestABillThatTheAppPaysYearsLaterIsThatBill(t *testing.T) {
	c := extraBill(t, nil)
	for i, has := range []struct {
		pays, next time.Month // the month whose bill is paid, and that of the oldest one that is still open then
	}{{3, 1}, {1, 2}, {2, 4}} {
		day := onDay(2026, 20, 22+i)
		if _, err := c.on(day).h.Recurring.Pay(t.Context(), recurring.Payment{ID: "extra", Due: onDay(2026, has.pays, 20), On: day}); err != nil {
			t.Fatal(err)
		}
		list := c.dues(onDay(2026, 20, 31))
		if at := slices.IndexFunc(list, func(one dues.Due) bool { return one.BillID == "recurring:extra" }); at < 0 || !list[at].Day.Equal(onDay(2026, has.next, 20)) {
			t.Errorf("the bill of month %d is paid, and the oldest open one has to be that of month %d: %s", has.pays, has.next, c.show(list))
		}
		if got := c.period0(); got.gone != int64(i+1)*100_00 {
			t.Errorf("August counts %v after %d bills", got, i+1)
		}
	}
}

// period0 is what the budget counts in the period with today.
func (c *debtHome) period0() goneDue {
	got, _ := c.period("b", c.now.Add(-12*time.Hour))
	return got
}

// A loan asks for $400.00 itself and has an extra bill of $100.00. The app books its interest with the payments. For 30 months it is paid,
// late, with more, or not at all, and in every second household a goal pays it off. Every month of the budget counts what a ledger by hand has, however many months the
// interest waited.
func TestInterestThatTheAppBooksBesideAnExtraBillCountsOnce(t *testing.T) {
	for seed := range uint64(16) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			r := rand.New(rand.NewPCG(seed, 4714))
			c := extraOnLoan(t, nil)
			account, _ := domain.AccountByID(c.app.Accounts(), "card")
			account.InterestRateAPR, account.OpeningBalance = aprOf(9), dollars(-30_000_00)
			c.must(c.app.PutAccount(account))
			hasGoal := seed%2 == 1
			if hasGoal {
				target, monthly := dollars(30_000_00), dollars(900_00)
				_, err := c.h.Goals.Add(t.Context(), goals.Draft{ID: "g", Name: "Loan gone", Measure: goals.Money, Currency: "USD", Target: &target, Monthly: &monthly, AccountID: "card", OwnerID: goals.Shared})
				c.must(err)
			}
			l := &longDebt{debtHome: c, kind: domain.TypeLoan, days: map[time.Time][2]int64{}}
			missed, pause, booked := int64(0), 0, int64(0)
			for m := time.Month(1); m <= 30; m++ {
				missed += 500_00
				if pause--; pause < 0 && r.IntN(6) == 0 {
					pause = 1 + r.IntN(9)
				}
				if pause >= 0 {
					continue
				}
				amount := missed
				if c.on(onDay(2026, m, 21)); hasGoal && missed == 500_00 {
					goal := c.goal()
					amount = goal.Needs.Amount + goal.Due.Amount
				} else if r.IntN(4) == 0 {
					amount += 250_00
				}
				c.pays(m, 21, amount)
				missed = 0
				for _, row := range c.rows() {
					if row.AccountID == "card" && !row.IsTransfer() && row.CategoryID == "" {
						row.CategoryID = "debt"
						c.must(c.app.PutTransaction(row))
					}
				}
			}
			c.on(onDay(2026, 30, 28))
			for _, row := range c.rows() {
				if row.AccountID != "card" {
					continue
				}
				was := l.days[row.Date]
				if row.IsTransfer() {
					was[1] += row.Amount.Amount
				} else {
					was[0] -= row.Amount.Amount
					booked++
				}
				l.days[row.Date] = was
			}
			l.check()
			if booked < 6 {
				t.Errorf("the app booked interest %d times only", booked)
			}
			if t.Failed() {
				t.Log(c.book("card"))
			}
		})
	}
}
