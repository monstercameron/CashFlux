// SPDX-License-Identifier: MIT

package safespend

import (
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
)

// guesses is how often askFor works out anew what is booked with what a goal asks for.
const guesses = 4

// askFor works out what a goal asks for each month and still this month. What is booked with a payment depends on how large
// it is: one that pays two due dates brings the taxes of both. So it is asked for the bills that are due first, and then for
// what the goal asks for with them, until nothing changes.
func (h Household) askFor(g *goalplan.Goal, debt domain.Account, due money.Money, owed Owed) error {
	months := map[time.Time]bool{} // that have a due date which is open
	for _, bill := range owed.All() {
		if pays(bill) == debt.ID {
			months[dateutil.MonthStart(bill.Named())] = true
		}
	}
	pay := due
	for n := range guesses {
		was := g.Charge
		if err := h.charge(g, debt, pay, len(months)); err != nil {
			return err
		}
		if err := applyDebtMonthly(g, debt, h.Today); err != nil {
			return err
		}
		asks, err := h.Rates.Convert(g.Needs, debt.Currency)
		if err != nil {
			return err
		}
		if pay.Amount = max(due.Amount, asks.Amount); n > 0 && g.Charge == was || !debt.IsInstallment() {
			break
		}
	}
	return nil
}

// charge adds to a goal what the payments on its debt do not take off it: the interest, taxes and insurance that the app
// books with them (repay). A payment of $1,017.58 on $6,000.00 at 6 % leaves $5,012.42. So a goal that is to pay that off in
// six months asks for the $30.00 as well, and does not take them for a part of the payment that is missing afterwards.
// A card is charged by its bank, and what that comes to is known when it is entered.
func (h Household) charge(g *goalplan.Goal, debt domain.Account, pay money.Money, open int) error {
	zero := money.Zero(g.TargetAmount.Currency)
	g.Charged, g.Charge, g.Taxes, g.Ahead = zero, zero, zero, zero
	if !debt.IsInstallment() {
		return nil
	}
	today := dateutil.CalendarDayUTC(h.Today)
	book := repay.NewBook(debt, h.Transactions, h.Today)
	charged, had := int64(0), false // whether this month has taxes already
	for _, row := range book.Rows {
		if day := dateutil.CalendarDayUTC(row.Date); day.After(today) || day.Before(dateutil.MonthStart(today)) || !goalplan.CountsFor(g.Goal, row) {
			continue
		}
		if repay.IsShare(debt.ID, row.ID) || book.IsCharge(row) {
			had = had || strings.HasPrefix(row.ID, repay.IncludedPrefix)
			var err error
			if charged, err = money.Sub(charged, book.Stated(row)); err != nil {
				return err
			}
		}
	}
	coming, ahead, err := h.coming(g, debt, pay, open, had)
	if err != nil {
		return err
	}
	for _, part := range []struct {
		to   *money.Money
		from money.Money
	}{{&g.Charged, money.New(charged, debt.Currency)}, {&g.Charge, coming}, {&g.Ahead, ahead}, {&g.Taxes, money.New(repay.Includes(debt), debt.Currency)}} {
		if *part.to, err = h.Rates.Convert(part.from, zero.Currency); err != nil {
			return err
		}
	}
	return nil
}

// coming is what is booked with the payments that are still to come this month: with an amount, or else with the usual
// payment or any other one. A payment that is late and larger than one due date pays the next one too, and brings the taxes of
// a later month. Those are counted in that month, unless the goal ends in this one: ahead are the ones that are booked already.
func (h Household) coming(g *goalplan.Goal, debt domain.Account, pay money.Money, open int, had bool) (coming, ahead money.Money, err error) {
	if h.Charges == nil {
		return money.Zero(debt.Currency), money.Zero(debt.Currency), nil
	}
	for _, other := range []money.Money{debt.MinPayment, money.New(1, debt.Currency)} {
		if !pay.IsPositive() {
			pay = other
		}
	}
	books, err := h.Charges(debt, pay)
	if err != nil {
		return coming, ahead, err
	}
	ahead, taxes := money.Zero(debt.Currency), books.Taxes
	if g.TargetDate.IsZero() || goalplan.MonthsLeft(dateutil.CalendarDayUTC(h.Today), g.TargetDate) > 1 {
		if !had {
			open = max(open, 1)
		}
		now, err := money.Mul(repay.Includes(debt), int64(open))
		if err != nil {
			return coming, ahead, err
		}
		taxes.Amount = min(taxes.Amount, now)
		if !g.Paused {
			ahead = books.Before
		}
	} else if taxes, err = taxes.Add(books.Ahead); err != nil {
		return coming, ahead, err
	}
	coming, err = books.Interest.Add(taxes)
	return coming, ahead, err
}

// applyDebtMonthly works out what a goal for a debt asks for in a month: what a person set, or the least amount that pays it
// off by its day (goalplan.LeastDebt, over all that is owed, so that the month in which goalplan.Paths gets there
// agrees). What was paid this month comes off it, with the part that went to interest and taxes.
func applyDebtMonthly(g *goalplan.Goal, debt domain.Account, today time.Time) error {
	from, owed, missing, err := startOf(g, today)
	if err != nil || missing <= 0 {
		return err
	}
	if !g.TargetDate.IsZero() {
		level, err := levelFor(g, debt, from, owed, missing)
		if err != nil {
			return err
		}
		byDay := money.New(level, g.TargetAmount.Currency)
		g.ByDay = &byDay
	}
	if set := g.Goal.MonthlyContribution; !set.IsPositive() {
		g.Part = g.ByDay
	} else if !g.Paused {
		part := money.New(min(set.Amount, missing), g.TargetAmount.Currency)
		g.Part = &part
	}
	if g.Part == nil || !g.Active() {
		return nil
	}
	paid, err := g.Aside.Add(g.Charged)
	if err != nil {
		return err
	}
	lacks, err := g.ToGo.Add(g.Charge)
	if err != nil {
		return err
	}
	left, err := g.Part.Sub(paid)
	if err != nil {
		return err
	}
	g.Needs = money.New(min(max(left.Amount, 0), lacks.Amount), g.TargetAmount.Currency)
	return nil
}

// startOf returns the day from which a goal for a debt is paid, and what was owed and what the goal lacked when that month
// began, both with what this month's payments are charged on top, and without the taxes that are booked for later months.
func startOf(g *goalplan.Goal, today time.Time) (from time.Time, owed, missing int64, err error) {
	if g.Paused {
		return dateutil.CalendarDayUTC(g.PausedUntil), g.DebtBalance.Amount, g.ToGo.Amount, nil
	}
	from = dateutil.CalendarDayUTC(today)
	start, err := g.Have.Sub(g.Aside)
	if err == nil {
		start, err = start.Add(g.Used)
	}
	if err != nil {
		return from, 0, 0, err
	}
	if missing = g.TargetAmount.Amount - start.Amount; missing <= 0 {
		return from, 0, 0, nil
	}
	if owed, err = money.Add(g.DebtBalance.Amount, g.Aside.Amount); err != nil {
		return from, 0, 0, err
	}
	owed = max(owed, 0)
	for _, charge := range []int64{g.Charged.Amount, g.Charge.Amount, -g.Ahead.Amount} {
		if owed, err = money.Add(owed, charge); err == nil {
			missing, err = money.Add(missing, charge)
		}
		if err != nil {
			return from, 0, 0, err
		}
	}
	return from, owed, missing, nil
}

// levelFor is the least equal payment from a day on that lowers a debt by what is missing until the day of the goal. Each of
// them pays the taxes and insurance of its month first. Those of the first month are in owed already, so one part of
// them comes off there.
func levelFor(g *goalplan.Goal, debt domain.Account, from time.Time, owed, missing int64) (int64, error) {
	apr, later, taxes := g.DebtAPR, g.DebtLater, g.Taxes.Amount
	if g.Paused {
		// The months are counted from the one in which the pause ends.
		now, after, _ := goalplan.DebtRates(debt, from)
		apr, later = now.APR, after
	} else {
		owed, missing = max(owed-taxes, 0), missing-taxes
	}
	rate, err := goalplan.DebtMonthlyRate(apr)
	if err != nil {
		return 0, err
	}
	level, err := goalplan.LeastDebt(owed, missing, goalplan.MonthsLeft(from, g.TargetDate), rate, later...)
	if err != nil {
		return 0, err
	}
	return money.Add(level, taxes)
}
