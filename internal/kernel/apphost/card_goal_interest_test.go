// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/store"
)

// cardGoal is a household on 2 March 2026 that owes $5,500.00 on a card at 24 % a year, with a goal to pay it off:
// $500.00 a month, or by a day.
func cardGoal(t *testing.T, monthly int64, by time.Time) *debtHome {
	card := domain.Account{ID: "card", Name: "Card", OwnerID: domain.GroupOwnerID, Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD",
		OpeningBalance: dollars(-5_500_00), InterestRateAPR: aprOf(24)}
	c := newDebtHome(t, onDay(2026, 3, 2), store.Dataset{Accounts: []domain.Account{checkingOf(), card}})
	target := dollars(5_500_00)
	draft := goals.Draft{ID: "g", Name: "Card gone", Measure: goals.Money, Currency: "USD", Target: &target, AccountID: "card", Day: by, OwnerID: goals.Shared}
	if monthly > 0 {
		amount := dollars(monthly)
		draft.Monthly = &amount
	}
	_, err := c.h.Goals.Add(t.Context(), draft)
	c.must(err)
	return c
}

// interestOn enters what the bank charges on the card.
func (c *debtHome) interestOn(day time.Time, amount int64) {
	c.t.Helper()
	c.must(c.app.PutTransaction(domain.Transaction{ID: "interest" + day.String(), AccountID: "card", CategoryID: "shop", Date: day, Payee: "Bank", Desc: "Interest charge", Amount: dollars(-amount)}))
}

// Of $500.00 a month, $110.00 are the interest and $390.00 lower the debt, as on a loan. It makes no difference whether the
// bank charges it before or after the payment.
func TestTheInterestOfACardIsPartOfItsGoalsAmount(t *testing.T) {
	for name, days := range map[string]struct{ charged, paid int }{"charged first": {3, 6}, "paid first": {6, 3}} {
		t.Run(name, func(t *testing.T) {
			c := cardGoal(t, 500_00, time.Time{})
			// By hand: 5,110.00 are owed after March, and each month brings 2 % and takes $500.00.
			finish, owed := onDay(2026, 3, 1), int64(5_110_00)
			for owed > 0 {
				finish, owed = dateutil.AddMonths(finish, 1), owed+(owed*2+50)/100-500_00
			}
			asks := int64(500_00)
			want := func(when string) {
				t.Helper()
				got := c.goal()
				page, err := c.h.Budgets.Page(t.Context(), budgets.View{})
				c.must(err)
				if got.Needs.Amount != asks || page.Goals.Amount.Amount != asks {
					t.Errorf("%s the goal asks for %v and Budgets for %v, want %d", when, got.Needs, page.Goals.Amount, asks)
				}
				row, err := c.h.Goals.Goal(t.Context(), "g")
				c.must(err)
				amount := dollars(500_00)
				same, err := c.h.Goals.Outcome(t.Context(), goals.OutcomeAsk{GoalID: "g", Monthly: &amount})
				c.must(err)
				if !row.Finish.Equal(finish) || !same.Finish.Equal(finish) {
					t.Errorf("%s it ends in %s, and in %s when $500.00 are tried, want %s", when, row.Finish.Format("Jan 2006"), same.Finish.Format("Jan 2006"), finish.Format("Jan 2006"))
				}
			}
			for day := 3; day <= 6; day++ {
				c.on(onDay(2026, 3, day))
				if day == days.charged {
					c.interestOn(c.now, 110_00)
					want("once the interest is entered")
				}
				if day == days.paid {
					c.send("chk", "card", dollars(500_00), onDay(2026, 3, day))
					asks = 0
					want("once it is paid")
				}
			}
			if left := c.debt("card").Owed.Amount; left != 5_110_00 {
				t.Errorf("%d is owed", left)
			}
		})
	}
}

// With a day the interest is spread over the months like everything else, and whoever pays what is asked for owes nothing on it.
func TestACardWithADaySpreadsItsInterest(t *testing.T) {
	c := cardGoal(t, 0, onDay(2026, 12, 31))
	first := int64(0)
	for m := time.March; m <= time.December; m++ {
		c.on(onDay(2026, m, 3))
		c.interestOn(c.now, (c.debt("card").Owed.Amount*2+50)/100)
		asks := c.goal().Needs.Amount
		if first == 0 {
			first = asks
		}
		if asks < first-5 || asks > first+5 {
			t.Errorf("in %s it asks for %d, and for %d in March", m, asks, first)
		}
		c.on(onDay(2026, m, 6))
		c.send("chk", "card", dollars(asks), onDay(2026, m, 6))
		if again := c.goal(); !again.Reached() && !again.Needs.IsZero() {
			t.Errorf("in %s it asks for %v once that is paid", m, again.Needs)
		}
	}
	if left := c.debt("card"); left.Owed != nil && !left.Owed.IsZero() {
		t.Errorf("%v is owed at the end", left.Owed)
	}
}

// $5,500.00 are owed on a card with a least payment of $300.00. Until its $110.00 of interest are entered, Debt takes the
// payment of this month to be charged with them. Once they are, they are in the $5,610.00, and the payment leaves $5,310.00.
func TestDebtChargesTheInterestOfACardOnce(t *testing.T) {
	c := cardGoal(t, 500_00, time.Time{})
	card, _, err := c.app.Store().GetAccount("card")
	c.must(err)
	card.DueDayOfMonth, card.MinPayment, card.Scope = 5, dollars(300_00), domain.ScopeShared
	c.must(c.app.PutAccount(card))
	first := func() int64 { return c.on(onDay(2026, 3, 4)).debt("card").Years[0].Months[0].Left.Amount }
	if left := first(); left != 5_310_00 {
		t.Errorf("before it is entered the first payment leaves %d", left)
	}
	c.interestOn(onDay(2026, 3, 3), 110_00)
	if left := first(); left != 5_310_00 {
		t.Errorf("once it is entered the first payment leaves %d", left)
	}
	c.send("chk", "card", dollars(300_00), onDay(2026, 3, 4))
	if left := first(); left != 5_310_00+106_20-300_00 {
		t.Errorf("the payment of April leaves %d", left)
	}
}
