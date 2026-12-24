// SPDX-License-Identifier: MIT

package credithealth

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/repay"
)

// dueMonths is how many past calendar months of due dates are judged.
const dueMonths = 3

// PaymentRecord counts the due dates of the last three full months.
type PaymentRecord struct {
	// Judged is how many due dates the records can say something about, over all cards.
	Judged int
	// Paid is how many of those had a payment in time.
	Paid int
}

// Score is the share of due dates paid in time, 0 to 100, or -1 when none could be judged.
func (r PaymentRecord) Score() int {
	if r.Judged == 0 {
		return -1
	}
	return r.Paid * 100 / r.Judged
}

// Payments judges each due date of each card in the three full months before now, by the rules of
// repay.Payments, which the Credit page uses too. A due date that those rules cannot judge is not
// counted: the card is newer, nothing was owed, a payment may still be booked, or money came in that
// may be a payment and may be a refund. Callers that know linked refunds or Bills due dates pass them
// through Inputs to Evaluate or EvaluateWithRates.
func Payments(cards []domain.Account, rows []domain.Transaction, balances map[string]int64, now time.Time) PaymentRecord {
	return paymentsFor(cards, Inputs{Accounts: cards, Transactions: rows, Balances: balances, Now: now})
}

func paymentsFor(cards []domain.Account, in Inputs) PaymentRecord {
	var out PaymentRecord
	today := dateutil.CalendarDayUTC(in.Now)
	for _, card := range cards {
		if card.DueDayOfMonth <= 0 {
			continue
		}
		balance, known := in.Balances[card.ID]
		// A card whose amounts are too large to add up cannot be judged.
		if record, err := payments(card, in, balance, known, today); err == nil {
			out.Judged += record.Judged
			out.Paid += record.Paid
		}
	}
	return out
}

func payments(card domain.Account, in Inputs, balance int64, known bool, today time.Time) (PaymentRecord, error) {
	rows := in.Transactions
	convention := reconcile.ConventionFor(card)
	stated := reconcile.Stated(balance, convention)
	for _, row := range rows {
		// The balance may include what is entered for later.
		if row.AccountID == card.ID && dateutil.CalendarDayUTC(row.Date).After(today) {
			var err error
			if stated, err = money.Sub(stated, reconcile.Stated(row.Amount.Amount, convention)); err != nil {
				return PaymentRecord{}, err
			}
		}
	}
	h := repay.Household{
		Accounts: in.Accounts,
		Items:    in.Recurring,
		Rows:     func(string) []domain.Transaction { return rows },
		Stated:   func(domain.Account) (int64, bool) { return stated, known },
		Refunds:  in.Refunds,
		Today:    today,
		Dealt:    in.Dealt,
	}
	of, err := h.Payments(card)
	if err != nil {
		return PaymentRecord{}, err
	}
	var out PaymentRecord
	month := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
	for back := 1; back <= dueMonths; back++ {
		due, err := of.On(bills.NextDue(card.DueDayOfMonth, month.AddDate(0, -back, 0)))
		if err != nil {
			return PaymentRecord{}, err
		}
		switch due.Verdict {
		case repay.Paid:
			out.Paid++
			out.Judged++
		case repay.Missed:
			out.Judged++
		}
	}
	return out, nil
}

// onTimeScore is the on-time factor of the estimate.
func onTimeScore(cards []domain.Account, in Inputs) int {
	return paymentsFor(cards, in).Score()
}
