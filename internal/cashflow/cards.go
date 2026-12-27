// SPDX-License-Identifier: MIT

package cashflow

import (
	"cmp"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// PaidOff is what a household paid to its cards beyond what was bought with them. What was bought is
// spending on the day it was bought, and paying for it is none. The rest pays off what was owed before, and
// that money leaves the accounts without ever being spending.
type PaidOff struct {
	// Total is for all months together, in the main currency, and Cards the part of each card by its id.
	Total money.Money
	Cards map[string]money.Money
	// Missing lists the currencies, sorted, of cards that have no exchange rate and are left out.
	Missing []string
}

// cardMonths is one card in some months, in its own currency.
type cardMonths struct {
	sign int64 // turns an entry into what it adds to what is owed
	// owed is what was owed before the months, with what was added in them and is in no sum of spending.
	owed int64
	// paid is what came from accounts that are no debt, less what was taken out to them.
	paid int64
	// bought is what was bought in the months, and earlier the same one month before.
	bought, earlier int64
	days            map[time.Time]int64 // the payments of a day
}

// PaidOffCards works out PaidOff for the whole months from start to before end. Pass transactions after
// refunds, from the first one on. Only the entries of the cards are looked at.
func PaidOffCards(transactions []domain.Transaction, accounts []domain.Account, rates currency.Rates, start, end time.Time) (PaidOff, error) {
	out := PaidOff{Total: money.Zero(rates.Base)}
	debts, cards := map[string]bool{}, map[string]*cardMonths{}
	for _, a := range accounts {
		debts[a.ID] = a.IsLiability()
		if accountkind.OfType(a.Type) != accountkind.Cards {
			continue
		}
		card := &cardMonths{sign: -a.InflowSign(), days: map[time.Time]int64{}}
		owed, err := money.Mul(a.OpeningBalance.Amount, card.sign)
		if err != nil {
			continue // Nobody can say what is owed on it, which the figures about it report.
		}
		card.owed, cards[a.ID] = owed, card
	}
	if len(cards) == 0 {
		return out, nil
	}
	shift := dateutil.AddMonths(start, -1)
	until := dateutil.AddMonths(end, -1)
	for i := range transactions {
		t := &transactions[i]
		card := cards[t.AccountID]
		if card == nil || !t.Date.Before(end) {
			continue
		}
		if err := card.add(t, start, shift, until, debts[t.TransferAccountID]); err != nil {
			return out, err
		}
	}
	for _, a := range accounts {
		card := cards[a.ID]
		if card == nil {
			continue
		}
		beyond, err := card.beyond()
		if err != nil {
			return out, err
		}
		if beyond == 0 {
			continue
		}
		code := cmp.Or(a.Currency, rates.Base)
		if !rates.Has(code) {
			out.Missing = append(out.Missing, code)
			continue
		}
		amount, err := rates.Convert(money.New(beyond, code), rates.Base)
		if err == nil {
			out.Total, err = out.Total.Add(amount)
		}
		if err != nil {
			return out, err
		}
		if out.Cards == nil {
			out.Cards = map[string]money.Money{}
		}
		out.Cards[a.ID] = amount
	}
	slices.Sort(out.Missing)
	out.Missing = slices.Compact(out.Missing)
	return out, nil
}

// add takes one entry of the card that lies before the end of the months.
func (c *cardMonths) add(t *domain.Transaction, start, shift, until time.Time, fromDebt bool) error {
	adds, err := money.Mul(t.Amount.Amount, c.sign)
	if err != nil {
		return err
	}
	purchase := !t.IsTransfer() && !t.IsBalanceCheckpoint() && t.CountsInReports() && (adds > 0 || t.IsMoneyBack())
	if purchase && !t.Date.Before(shift) && t.Date.Before(until) {
		if c.earlier, err = money.Add(c.earlier, adds); err != nil {
			return err
		}
	}
	switch {
	case t.Date.Before(start):
		c.owed, err = money.Add(c.owed, adds)
	case purchase:
		c.bought, err = money.Add(c.bought, adds)
	case t.IsTransfer() && !fromDebt:
		if c.paid, err = money.Sub(c.paid, adds); err == nil && adds < 0 {
			day := dateutil.CalendarDayUTC(t.Date)
			c.days[day], err = money.Sub(c.days[day], adds)
		}
	case adds > 0: // Moved here from another debt, corrected, or left out of all sums by choice.
		c.owed, err = money.Add(c.owed, adds)
	}
	return err
}

func (c *cardMonths) beyond() (int64, error) {
	payments := make([]int64, 0, len(c.days))
	for _, paid := range c.days {
		payments = append(payments, paid)
	}
	return BeyondBought(c.owed, c.paid, max(c.bought, c.earlier), payments)
}

// BeyondBought returns how much of what was paid to a card in some months is no payment for what was bought
// with it, and goes on. owed is what was owed before, and what is paid beyond that is for things that will be
// bought and count then. payments are those of each day: one that is more than twice as large as every other
// is a single payoff, and goes on only as much as the next largest. Nothing goes on after one payment. See
// CashFlux.CardPayoff in formal/lean.
func BeyondBought(owed, paid, bought int64, payments []int64) (int64, error) {
	var first, second int64
	for _, p := range payments {
		if p > first {
			first, second = p, first
		} else if p > second {
			second = p
		}
	}
	once := int64(0)
	if first-second > second { // more than twice as large; neither is below zero
		once = first - second
	}
	left, err := money.Sub(paid, max(bought, once))
	return max(min(left, owed), 0), err
}
