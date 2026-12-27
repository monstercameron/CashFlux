// SPDX-License-Identifier: MIT

package repay

import (
	"math"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

// GraceDays is how long after a due date a payment still counts for it. A payment is often recorded
// some days after it was made, on the day the bank posted it. Whoever shows such a payment says on
// which day it was booked: the records cannot tell whether it was made in time (ADR 0002, rule 14).
const GraceDays = 5

// Verdict says what the records tell about one due date.
type Verdict string

// The verdicts.
const (
	// Paid is a due date with a payment, or one that somebody marked as paid.
	Paid Verdict = "paid"
	// Missed has none, something was owed, and its days are over.
	Missed Verdict = "missed"
	// Waiting has none yet. The due date has passed, but a payment made in time may still be booked.
	Waiting Verdict = "waiting"
	// Unsure has no payment, but money came in that may be one.
	Unsure Verdict = "unsure"
	// Unjudged is a due date whose records start later than its bill, for which nothing was owed, or
	// that has not passed.
	Unjudged Verdict = "unjudged"
)

// Due is one due date of a debt.
type Due struct {
	Day time.Time
	// From and To are the days in which a payment counts for it, both included.
	From, To time.Time
	// Amount is what was paid in them, in minor units. Nothing Unsure is in it.
	Amount int64
	// Booked is the day of the first payment, or zero without one.
	Booked time.Time
	// Unsure is the money that came in and may be a payment, in the order of the entries.
	Unsure  []Credit
	Verdict Verdict
}

// DaysAfter is how many days after the due date the first payment was booked. It is zero for one that
// was booked by then, and without a payment.
func (d Due) DaysAfter() int {
	if !d.Booked.After(d.Day) {
		return 0
	}
	return dateutil.DaysBetween(d.Day, d.Booked)
}

// Payments are the entries of one debt that say when it was paid.
type Payments struct {
	account   domain.Account
	today     time.Time
	moves     []move
	first     time.Time
	knownFrom time.Time // earliest due date known to be open (e.g. from a linked recurring item)
	owed      int64     // below zero when more was paid than was owed
	known     bool
	settled   func(due time.Time) (bool, error)
	// dealtOn is the day on which a due date that is settled was dealt with, or zero when no payment of
	// this debt was meant.
	dealtOn func(due time.Time) (time.Time, error)
	// names has the due date that the app booked a payment for, by the id of its entry.
	names map[string]time.Time
	// bill is what the household pays each month when it has a bill for the debt.
	bill *billed

	allocMu    sync.Mutex
	allocReady bool
	alloc      map[time.Time]paymentShare
}

// billed is the bill that a household has for the payments of a debt.
type billed struct {
	// amount is what it asks for from the month of a day on, and least the smallest payment of the lender in the
	// same currency.
	amount money.Money
	from   time.Time
	least  int64
	// added is the day on which the household added the bill, or zero when that is not known.
	added time.Time
	// moves are those of the debt with every payment in that currency.
	moves []move
}

// currency is the one in which what a due date asks for and what was given to it are compared.
func (p *Payments) currency() string {
	if p.bill != nil {
		return p.bill.amount.Currency
	}
	return p.account.Currency
}

// counted are the moves in that currency.
func (p *Payments) counted() []move {
	if p.bill != nil {
		return p.bill.moves
	}
	return p.moves
}

func (p *Payments) least() int64 {
	if p.bill != nil {
		return p.bill.least
	}
	return least(p.account)
}

// asks is what a due date asks for: the bill of the household from the month on in which it is due next,
// and before that the payment that is saved for the debt. What the bill came to then is not known.
func (p *Payments) asks(due time.Time) int64 {
	if p.bill != nil && Months(p.bill.from, due) >= 0 {
		return p.bill.amount.Amount
	}
	return p.least()
}

type move struct {
	id  string
	day time.Time
	in  int64 // what it does to the balance as a person reads it
	pay int64 // the part of it that is a payment
	// unsure is set when it may be a payment.
	unsure *Credit
}

// NewPayments reads the payments of a debt up to today. stated is its balance at the end of today as
// a person reads it, and known says whether it could be worked out. settled reports whether somebody
// marked a due date as paid; nil means that nobody can.
//
// A payment is money that came in from another account, whatever sign the account stores a debt with,
// and an expense that was linked to its bill. A correction of the balance is none. Nor is a refund:
// money that refunds names by the id of its entry, or that comes from somebody the debt had bought
// from. Any other money that came in is Unsure.
func NewPayments(account domain.Account, rows []domain.Transaction, refunds map[string]bool, stated int64, known bool, today time.Time, settled func(due time.Time) (bool, error)) (*Payments, error) {
	return newPayments(account, rows, refunds, stated, known, today, settled, nil)
}

func newPayments(account domain.Account, rows []domain.Transaction, refunds map[string]bool, stated int64, known bool, today time.Time, settled func(due time.Time) (bool, error), loadBuys func(reconcile.Convention) purchases) (*Payments, error) {
	return newPaymentsCached(account, rows, refunds, stated, known, today, settled, loadBuys, nil, currency.Rates{})
}

func newPaymentsCached(account domain.Account, rows []domain.Transaction, refunds map[string]bool, stated int64, known bool, today time.Time, settled func(due time.Time) (bool, error), loadBuys func(reconcile.Convention) purchases, loadMoves func(reconcile.Convention) ([]move, time.Time), rates currency.Rates) (*Payments, error) {
	p := &Payments{account: account, today: dateutil.CalendarDayUTC(today), known: known, settled: settled}
	if known {
		var err error
		if p.owed, err = money.Neg(stated); err != nil {
			return nil, err
		}
	}
	convention := reconcile.ConventionFor(account)
	if loadMoves != nil {
		p.moves, p.first = loadMoves(convention)
		return p, nil
	}
	p.moves, p.first = buildMoves(account, rows, refunds, p.today, convention, loadBuys, rates)
	return p, nil
}

func buildMoves(account domain.Account, rows []domain.Transaction, refunds map[string]bool, today time.Time, convention reconcile.Convention, loadBuys func(reconcile.Convention) purchases, rates currency.Rates) ([]move, time.Time) {
	var (
		moves []move
		first time.Time
		buys  purchases
	)
	for i := range rows {
		row := &rows[i]
		m := move{id: row.ID, day: dateutil.CalendarDayUTC(row.Date)}
		if m.day.After(today) {
			continue
		}
		switch {
		case row.AccountID == account.ID:
			m.in = reconcile.Stated(row.Amount.Amount, convention)
			switch {
			case m.in <= 0 || corrects(*row):
			case row.IsTransfer():
				m.pay = m.in
			case !refunds[row.ID]:
				if buys == nil {
					if loadBuys != nil {
						buys = loadBuys(convention)
					} else {
						buys = bought(account, rows)
					}
				}
				if !buys.refunds(*row, m) {
					m.unsure = &Credit{ID: row.ID, Day: m.day, Amount: m.in, Name: name(*row)}
				}
			}
		case row.BillAccountID == account.ID:
			m.pay = inCurrencyOf(account, row.Amount, rates)
		default:
			continue
		}
		moves = append(moves, m)
		if first.IsZero() || m.day.Before(first) {
			first = m.day
		}
	}
	return moves, first
}

// inCurrencyOf is the size of an expense that was linked to the bill of a debt, in the currency of the debt.
// Without an exchange rate it is the payment that is saved, because somebody said that it paid the bill.
func inCurrencyOf(account domain.Account, amount money.Money, rates currency.Rates) int64 {
	size, err := amount.AbsChecked()
	if err != nil {
		size.Amount = math.MaxInt64
	}
	if size.Currency == account.Currency || size.Currency == "" {
		return size.Amount
	}
	if size, err = rates.Convert(size, account.Currency); err != nil {
		return max(1, least(account))
	}
	return size.Amount
}

// On returns what the records say about a due date of the debt. It judges the history of whether
// money came in during this due date's own window [From, To] and stays as it is even when an early
// payment in [From, due) went to cover a missed prior due date; Done, PaidFor, PaidOn, Rest and
// Behind use the once-per-cent oldest-first assignment instead.
func (p *Payments) On(due time.Time) (Due, error) {
	out := Due{Day: due, From: p.opens(due), To: due.AddDate(0, 0, GraceDays), Verdict: Unjudged}
	later := int64(0)
	for _, m := range p.moves {
		if m.day.Before(out.From) {
			continue
		}
		var err error
		if later, err = money.Add(later, m.in); err != nil {
			return Due{}, err
		}
		if m.day.After(out.To) {
			continue
		}
		if m.unsure != nil {
			out.Unsure = append(out.Unsure, *m.unsure)
		}
		if m.pay <= 0 {
			continue
		}
		if out.Amount, err = money.Add(out.Amount, m.pay); err != nil {
			return Due{}, err
		}
		if out.Booked.IsZero() || m.day.Before(out.Booked) {
			out.Booked = m.day
		}
	}
	marked := false
	if p.settled != nil {
		var err error
		if marked, err = p.settled(due); err != nil {
			return Due{}, err
		}
	}
	owedThen, err := money.Add(p.owed, later)
	if err != nil {
		return Due{}, err
	}
	switch {
	case marked || out.Amount > 0:
		out.Verdict = Paid
	case p.first.IsZero() || !p.first.Before(out.From), !due.Before(p.today), p.known && owedThen <= 0:
		// The records start later than this bill, there is still time, or nothing was owed.
	case len(out.Unsure) > 0:
		out.Verdict = Unsure
	case !out.To.Before(p.today):
		out.Verdict = Waiting
	default:
		out.Verdict = Missed
	}
	return out, nil
}

// Past returns the due dates of the last months before today, the latest first. It is empty when
// the account has no payment day.
func (p *Payments) Past(months int) ([]Due, error) {
	day := p.account.DueDayOfMonth
	if day <= 0 {
		return nil, nil
	}
	var out []Due
	due := previous(day, p.today)
	for range months {
		d, err := p.On(due)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
		due = previous(day, due)
	}
	return out, nil
}

// opens is the first day on which a payment counts for a due date: the day after the statement was
// closed, or after the bill before it stopped waiting for a payment, whichever is later.
func (p *Payments) opens(due time.Time) time.Time {
	from := previous(dayOf(p.account), due).AddDate(0, 0, GraceDays)
	if p.account.StatementDay > 0 {
		if closed := previous(p.account.StatementDay, due); closed.After(from) {
			from = closed
		}
	}
	return from.AddDate(0, 0, 1)
}

// previous is the last day before another one that falls on a day of the month.
func previous(day int, before time.Time) time.Time {
	month := time.Date(before.Year(), before.Month(), 1, 0, 0, 0, 0, time.UTC)
	if due := bills.NextDue(day, month); due.Before(before) {
		return due
	}
	return bills.NextDue(day, month.AddDate(0, -1, 0))
}
