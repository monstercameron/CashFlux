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
	// Unjudged is a due date whose records start later than its bill, for which nothing was owed, that
	// has not passed, or after which somebody confirmed what is owed.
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
	// confirmed are the days on which somebody said what is owed on a loan, in order. See judge.
	confirmed []time.Time
	owed      int64 // below zero when more was paid than was owed
	known     bool
	// settled is for a debt of which no household is known: it says whether somebody dealt with a due date.
	settled func(due time.Time) (bool, error)
	// read returns the due dates of a month as the household is asked for them, and months has those that were read.
	read    func(due time.Time) (month, error)
	monthMu sync.Mutex
	months  map[time.Time]month
	// listedFrom is the first due date that a bill still lists, or zero.
	listedFrom time.Time
	// names has the due date that the app booked a payment for, by the id of its entry.
	names map[string]bookedFor
	// worthOf returns what a payment on the debt is worth in another currency. Without it a payment is worth its own.
	worthOf func(m move, code string) (worth, error)
	// onlyOwn says that a whole payment in the days of a due date that is paid already is something extra, and regular
	// has due dates that ask for less than what is saved for the debt. Both are for Book.paidDues.
	onlyOwn bool
	regular map[time.Time]int64

	allocMu    sync.Mutex
	allocReady bool
	alloc      map[time.Time]monthShare
	passed     map[string]time.Time
	snap       *assigning
}

// bookedFor names the due date of a bill.
type bookedFor struct {
	bill  string
	named time.Time
}

// worth is what a payment comes to in a currency.
type worth struct {
	amount int64
	// known says that it could be worked out, and always that it could on all of the day of the payment.
	known, always bool
}

// least is the smallest payment of the lender, as it was on a due date.
func (p *Payments) least(due time.Time) int64 {
	if once, ok := p.regular[due]; ok {
		return once
	}
	return leastOn(p.account, due)
}

// worth returns what a piece of a payment comes to in a currency.
func (p *Payments) worth(x piece, code string) (worth, error) {
	if code == p.account.Currency || p.worthOf == nil {
		return worth{x.own, true, true}, nil
	}
	whole, err := p.worthOf(x.move, code)
	switch {
	case err != nil:
	case code == x.code:
		whole.amount = x.left
	case x.own != x.pay:
		whole.amount, err = money.MulDiv(whole.amount, x.own, x.pay, money.RoundHalfAwayFromZero)
	}
	return whole, err
}

// pays reports whether what a due date got is all that it asks for. As long as nobody knew an exchange rate, the
// smallest payment of the lender was what a bill in another currency asked for, and it still pays it.
func (p *Payments) pays(due time.Time, got share, asks money.Money) bool {
	return got.own > 0 && (got.in(asks.Currency) >= asks.Amount || got.noRate && got.own >= p.least(due))
}

// closed reports whether the statement before a due date was closed before a day, so that it is known what the
// due date asks for. A loan has no statement. Nobody knows it of a card without the day of its statement.
func (p *Payments) closed(due, day time.Time) bool {
	if p.account.StatementDay <= 0 {
		return !p.account.Type.IsRevolving()
	}
	return previous(p.account.StatementDay, due).Before(day)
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
			m.pay = inCurrencyOf(account, row.Amount, m.day, rates)
		default:
			continue
		}
		moves = append(moves, m)
		if !m.day.IsZero() && !dateutil.Mistyped(m.day) && (first.IsZero() || m.day.Before(first)) {
			first = m.day
		}
	}
	return moves, first
}

// absMoney returns the magnitude of m, clamping math.MinInt64 so damaged records never panic.
func absMoney(m money.Money) money.Money {
	out, err := m.AbsChecked()
	if err != nil {
		return money.New(math.MaxInt64, m.Currency)
	}
	return out
}

// inCurrencyOf is the size of an expense that was linked to the bill of a debt, in the currency of the debt, at
// the exchange rate of its day. Without one it is the payment that is saved, because somebody said that it paid the
// bill.
func inCurrencyOf(account domain.Account, amount money.Money, day time.Time, rates currency.Rates) int64 {
	size, err := amount.AbsChecked()
	if err != nil {
		size.Amount = math.MaxInt64
	}
	if size.Currency == account.Currency || size.Currency == "" {
		return size.Amount
	}
	converted, _, always, err := rates.ConvertOn(size, account.Currency, day)
	if err != nil || !always {
		return max(1, leastOn(account, day), converted.Amount)
	}
	return converted.Amount
}

// On returns what the records say about a due date of the debt. It judges the history of whether
// money came in during this due date's own window [From, To] and stays as it is even when an early
// payment in [From, due) went to cover a missed prior due date; Done, PaidFor, PaidOn, Rest and
// Behind use the once-per-cent oldest-first assignment instead. A payment in the days of a due date that was
// paid already is for the next one, here as well.
func (p *Payments) On(due time.Time) (Due, error) {
	if _, err := p.allocate(); err != nil {
		return Due{}, err
	}
	out := Due{Day: due, From: p.opens(due), To: due.AddDate(0, 0, GraceDays), Verdict: Unjudged}
	later := int64(0)
	for _, m := range p.moves {
		to, passed := p.passed[m.id]
		here := passed && to.Equal(due)
		if m.day.Before(out.From) && !here {
			continue
		}
		var err error
		if !m.day.Before(out.From) {
			if later, err = money.Add(later, m.in); err != nil {
				return Due{}, err
			}
		}
		if m.day.After(out.To) {
			continue
		}
		if m.unsure != nil {
			out.Unsure = append(out.Unsure, *m.unsure)
		}
		if m.pay <= 0 || passed && !here {
			continue
		}
		if out.Amount, err = money.Add(out.Amount, m.pay); err != nil {
			return Due{}, err
		}
		if out.Booked.IsZero() || m.day.Before(out.Booked) {
			out.Booked = m.day
		}
	}
	m, err := p.month(due)
	if err != nil {
		return Due{}, err
	}
	owedThen, err := money.Add(p.owed, later)
	if err != nil {
		return Due{}, err
	}
	switch {
	case m.paidByHand() || out.Amount > 0:
		out.Verdict = Paid
	case m.over(), !m.known() && (p.first.IsZero() || !p.first.Before(out.From)), !due.Before(p.today), p.known && owedThen <= 0:
		// What is owed was confirmed since, the records start later than this bill, there is still time, or nothing was owed.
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

// opens is the first day on which the lender counts a payment for a due date: the day after the statement was
// closed, or after the one before it stopped waiting for a payment, whichever is later. begins is the same for what the
// household is asked for.
func (p *Payments) opens(due time.Time) time.Time {
	from := previous(dayOf(p.account), due).AddDate(0, 0, GraceDays)
	if p.account.StatementDay > 0 {
		if closed := previous(p.account.StatementDay, due); closed.After(from) {
			from = closed
		}
	}
	return from.AddDate(0, 0, 1)
}

// begins is the first day on which a payment is for the due dates of a month: when the days of the month before are over,
// but not after its own first due date, because a bill can be due on any day of the month.
func (p *Payments) begins(due time.Time) (time.Time, error) {
	before, err := p.month(previous(dayOf(p.account), due))
	if err != nil {
		return time.Time{}, err
	}
	m, err := p.month(due)
	if err != nil {
		return time.Time{}, err
	}
	from := before.last().AddDate(0, 0, GraceDays)
	if p.account.StatementDay > 0 {
		from = later(from, previous(p.account.StatementDay, due))
	}
	if from = from.AddDate(0, 0, 1); from.After(m.first()) {
		from = m.first()
	}
	return from, nil
}

// previous is the last day before another one that falls on a day of the month.
func previous(day int, before time.Time) time.Time {
	month := time.Date(before.Year(), before.Month(), 1, 0, 0, 0, 0, time.UTC)
	if due := bills.NextDue(day, month); due.Before(before) {
		return due
	}
	return bills.NextDue(day, month.AddDate(0, -1, 0))
}
