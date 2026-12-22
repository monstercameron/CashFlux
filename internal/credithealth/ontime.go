// SPDX-License-Identifier: MIT

package credithealth

import (
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

const (
	// dueMonths is how many past calendar months of due dates are judged.
	dueMonths = 3
	// graceDays is how long after a due date a payment still counts as on time. A payment is often
	// recorded some days after it was made, on the day the bank posted it.
	graceDays = 5
	// correctionPrefix starts the ID of the row that makes a balance match a statement.
	correctionPrefix = "reconcile-adjust-"
)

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

// Payments judges each due date of each card in the three full months before now.
//
// A payment is money that enters the card, whatever sign the account stores a debt with. It counts for
// a bill when it comes after the statement was closed and at most graceDays after the due date, so
// paying three weeks early is on time. Without a statement day the bill starts where the one before
// it ends. A refund cannot be told from a payment and counts as one.
//
// A due date without a payment is missed only when the records can show that: they reach back to the
// start of the bill, and something was owed then. A card that was new, or paid off, missed nothing.
func Payments(cards []domain.Account, rows []domain.Transaction, balances map[string]int64, now time.Time) PaymentRecord {
	var out PaymentRecord
	for _, card := range cards {
		if card.DueDayOfMonth <= 0 {
			continue
		}
		balance, known := balances[card.ID]
		record := payments(card, rows, balance, known, now)
		out.Judged += record.Judged
		out.Paid += record.Paid
	}
	return out
}

func payments(card domain.Account, rows []domain.Transaction, balance int64, known bool, now time.Time) PaymentRecord {
	type move struct {
		day     time.Time
		inflow  int64
		payment bool
	}
	sign := card.InflowSign()
	var moves []move
	var first time.Time
	for _, row := range rows {
		linked := row.BillAccountID == card.ID && row.AccountID != card.ID
		if row.AccountID != card.ID && !linked {
			continue
		}
		at := move{day: dateutil.DayStart(row.Date)}
		if linked {
			at.payment = row.Amount.Amount != 0
		} else {
			at.inflow = row.Amount.Amount * sign
			correction := row.IsBalanceCheckpoint() || strings.HasPrefix(row.ID, correctionPrefix)
			at.payment = at.inflow > 0 && !correction
		}
		moves = append(moves, at)
		if first.IsZero() || at.day.Before(first) {
			first = at.day
		}
	}

	var out PaymentRecord
	month := dateutil.MonthStart(now)
	for back := 1; back <= dueMonths; back++ {
		// A payment is for this due date when it falls in (from, until].
		due := dueDate(month, -back, card.DueDayOfMonth)
		until := due.AddDate(0, 0, graceDays)
		from := dueDate(month, -back-1, card.DueDayOfMonth).AddDate(0, 0, graceDays)
		if card.StatementDay > 0 {
			closed := dueDate(month, -back, card.StatementDay)
			if !closed.Before(due) {
				closed = dueDate(month, -back-1, card.StatementDay)
			}
			if closed.After(from) {
				from = closed
			}
		}
		paid, later := false, int64(0)
		for _, at := range moves {
			if !at.day.After(from) {
				continue
			}
			later += at.inflow
			if at.payment && !at.day.After(until) {
				paid = true
			}
		}
		switch {
		case paid:
			out.Judged++
			out.Paid++
		case first.IsZero() || first.After(from):
			// The card's records start later than this bill, so they cannot show a missed payment.
		case !known || balance*sign-later < 0:
			out.Judged++
		}
	}
	return out
}

// dueDate is the due date in the month that many months from month, a first of the month. A due day
// that the month does not have is its last day.
func dueDate(month time.Time, months, day int) time.Time {
	last := month.AddDate(0, months+1, -1).Day()
	return month.AddDate(0, months, min(day, last)-1)
}

// onTimeScore is the on-time factor of the estimate.
func onTimeScore(cards []domain.Account, in Inputs) int {
	return Payments(cards, in.Transactions, in.Balances, in.Now).Score()
}
