// SPDX-License-Identifier: MIT

package repay

import (
	"cmp"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payoff"
)

// BankCharge is the interest of this month that is not in the balance of a card yet, in minor units of the card. It counts from
// the first day of the month to the last one, also when the bill is paid or its day has passed, until somebody enters what the
// bank took or confirms the balance after the day on which the bank takes it. A month that is over adds nothing any more: what
// is owed then is what the balance says.
//
// It is a month of interest on what is owed today with the payments of this month put back, so that a payment changes
// nothing about it. An entry for a later day of this month says it better than the rate. See expected in CashFlux.DebtGoal.
func (h Household) BankCharge(card domain.Account) (int64, error) {
	stated, known := h.Stated(card)
	if card.IsInstallment() || !known {
		return 0, nil
	}
	today := dateutil.CalendarDayUTC(h.Today)
	owed, later, entered := max(-stated, 0), int64(0), false
	if owed == 0 || h.confirmedWithCharge(card, today) {
		return 0, nil // nothing more is asked for on a debt that is paid off
	}
	for _, row := range h.Rows(card.ID) {
		day := dateutil.CalendarDayUTC(row.Date)
		if row.AccountID != card.ID || !dateutil.MonthStart(day).Equal(dateutil.MonthStart(today)) {
			continue
		}
		lowers, err := row.Amount.Mul(card.InflowSign())
		if err != nil {
			return 0, err
		}
		switch interest := lookback.IsInterest(row, h.Categories[row.CategoryID]); {
		case interest && day.After(today):
			later, err = money.Sub(later, lowers.Amount)
			entered = true
		case interest:
			entered = entered || lowers.IsNegative()
		case row.IsTransfer() && lowers.IsPositive() && !day.After(today):
			owed, err = money.Add(owed, lowers.Amount)
		}
		if err != nil {
			return 0, err
		}
	}
	if entered {
		return max(later, 0), nil
	}
	return Interest(owed, rateIn(card, today, 0), 1)
}

// confirmedWithCharge reports whether somebody said what is owed on a card after the bank charged it this month: after the day
// of the statement, or else that of the bill, or on any day when the card has neither.
func (h Household) confirmedWithCharge(card domain.Account, today time.Time) bool {
	charged := dateutil.MonthStart(today).AddDate(0, 0, -1)
	if day := cmp.Or(card.StatementDay, card.DueDayOfMonth); day > 0 {
		charged = payoff.PaymentDate(today, day, 0)
	}
	return slices.ContainsFunc(confirmedOn(card, h.now()), func(day time.Time) bool { return day.After(charged) && !day.After(today) })
}

// rateIn is the yearly rate of a card in a month from this one on: that of its payment day there.
func rateIn(card domain.Account, today time.Time, month int) float64 { // float: the rate as the account stores it
	day := card.DueDayOfMonth
	if day <= 0 {
		day = today.Day()
	}
	return card.RateAPROnOrZero(payoff.PaymentDate(dateutil.MonthStart(today), day, month))
}

// ChargedByBank puts the interest that the bank of a card charges until its first open payment into that payment: what is
// still to come this month (BankCharge), and that of every later month up to the payment on what is owed then.
func (h Household) ChargedByBank(card domain.Account, open Open) (Open, error) {
	stated, known := h.Stated(card)
	if card.IsInstallment() || !known || stated >= 0 {
		return open, nil
	}
	interest, err := h.BankCharge(card)
	if err != nil {
		return open, err
	}
	owed, err := money.Add(-stated, interest)
	if err != nil {
		return open, err
	}
	today := dateutil.CalendarDayUTC(h.Today)
	var rates []float64 // float: as the account stores them
	for month := 1; month <= Months(today, open.Due); month++ {
		rates = append(rates, rateIn(card, today, month))
	}
	later, err := InterestAt(owed, rates)
	if err == nil {
		interest, err = money.Add(interest, later)
	}
	if err != nil {
		return open, err
	}
	open.Interest = &interest
	if open.MoreMonths = len(rates); interest == later {
		open.MoreMonths-- // that of this month is entered
	}
	if len(open.Lines) > 0 {
		open.Lines[0].Interest = interest
	}
	return open, nil
}
