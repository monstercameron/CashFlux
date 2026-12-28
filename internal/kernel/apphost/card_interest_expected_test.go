// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// Nobody has entered the interest of March on a card, and Goals and Debt count it all the same, from the first of the month to
// the last and also once the bill of the 5th is paid. By hand, for $980.00 at 24 % and $500.00 a month: 980.00 + 19.60 - 500.00 =
// 499.60, then 499.60 + 9.99 - 500.00 = 9.59, so the third payment is the last. Without the interest of March it would be the second.
func TestInterestThatNobodyEnteredCountsOnEveryPage(t *testing.T) {
	never := time.Time{}
	for name, has := range map[string]struct {
		code               string
		owed, apr, monthly int64 // in the currency of the card
		asks               int64 // this month, in dollars
		finish             time.Time
	}{
		"0 %":                                {"USD", 980_00, 0, 500_00, 500_00, onDay(2026, 4, 1)},
		"24 %":                               {"USD", 980_00, 24, 500_00, 500_00, onDay(2026, 5, 1)},
		"the last month":                     {"USD", 100_00, 24, 500_00, 102_00, onDay(2026, 3, 1)},
		"more interest than payment":         {"USD", 9_000_00, 24, 150_00, 150_00, never},
		"a card in euros, a goal in dollars": {"EUR", 490_00, 24, 250_00, 500_00, onDay(2026, 5, 1)},
	} {
		t.Run(name, func(t *testing.T) {
			worth := int64(1)
			if has.code == "EUR" {
				worth = 2
			}
			card := domain.Account{ID: "card", Name: "Card", OwnerID: domain.GroupOwnerID, Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: has.code,
				OpeningBalance: money.New(-has.owed, has.code), InterestRateAPR: aprOf(float64(has.apr)), DueDayOfMonth: 5, MinPayment: money.New(20_00, has.code)}
			c := newDebtHome(t, onDay(2026, 3, 1), store.Dataset{Accounts: []domain.Account{checkingOf(), card},
				Settings: store.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 2})}})
			target, monthly := dollars(has.owed*worth), dollars(has.monthly*worth)
			_, err := c.h.Goals.Add(t.Context(), goals.Draft{ID: "g", Name: "Card gone", Measure: goals.Money, Currency: "USD", Target: &target, AccountID: "card", Monthly: &monthly, OwnerID: goals.Shared})
			c.must(err)
			if asks := c.goal(); asks.Needs.Amount+asks.Due.Amount != has.asks {
				t.Errorf("the goal asks for %v and the bill for %v, want %d", asks.Needs, asks.Due, has.asks)
			}
			same := func(when string, want time.Time) {
				t.Helper()
				row, err := c.h.Goals.Goal(t.Context(), "g")
				c.must(err)
				extra := (has.monthly - 20_00) * worth
				page, err := c.h.Debt.Page(t.Context(), debt.View{Extra: fmt.Sprintf("%d.%02d", extra/100, extra%100)})
				c.must(err)
				done := time.Time{}
				if page.Plan != nil && !page.Plan.Chosen.Done.IsZero() {
					done = dateutil.MonthStart(page.Plan.Chosen.Done)
				}
				if !row.Finish.Equal(want) || !done.Equal(want) {
					t.Errorf("%s Goals ends in %s and Debt in %s, want %s", when, row.Finish.Format("Jan 2006"), done.Format("Jan 2006"), want.Format("Jan 2006"))
				}
			}
			same("on the first", has.finish)
			if has.asks < has.monthly*worth {
				return // its payment is the last one
			}
			c.on(onDay(2026, 3, 4)).send("chk", "card", monthly, onDay(2026, 3, 4))
			same("once March is paid", has.finish)
			c.on(onDay(2026, 3, 28))
			same("at the end of the month", has.finish)
			if has.apr > 0 {
				c.must(c.app.PutTransaction(domain.Transaction{ID: "interest", AccountID: "card", CategoryID: "shop", Date: onDay(2026, 3, 28), Desc: "Interest", Amount: money.New(-has.owed*has.apr/1200, has.code)}))
			}
			same("once it is entered", has.finish)
		})
	}
}
