// SPDX-License-Identifier: MIT

package repay

import (
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Line is one open due date of a debt, as Bills lists it. Amounts are in the currency of the debt.
type Line struct {
	// Day is the one on which it is due. It can have passed.
	Day time.Time
	// Amount is what is left of it, and Includes the taxes and insurance that are booked when it is paid.
	Amount, Includes int64
	// Interest is what is booked with it, when Open knows that.
	Interest int64
	way      planned
}

// Toward is what a line pays of the interest and the debt.
func (l Line) Toward() int64 { return l.Amount - l.Includes }

// searched is how many times Begin looks further ahead for an open due date, three months each time.
const searched = 40

// Begin returns where the payments on a debt go on, and false when no due date of it is open, or it asks for no payment
// by itself. That is the oldest open due date of all its bills, late or not, and what has to be paid in the same calendar
// month: interest is booked once in it. What the app still has to book on days in earlier months comes before that and is
// counted as made. After it the debt goes on with each, from EachMonth, every month. Bills, Home and Credit list the same due dates with the same amounts, so no page names another payment as the next one.
func (h Household) Begin(account domain.Account, each money.Money) (Open, bool, error) {
	if !hasBill(account) || !each.IsPositive() {
		return Open{}, false, nil
	}
	today := dateutil.CalendarDayUTC(h.Today)
	var lines []Line
	whole := int64(0) // what the lines ask for as if the debt was larger
	for n := 0; n < searched && len(lines) == 0; n++ {
		list, err := h.asked(account, dateutil.AddMonths(today, n*aheadOf))
		if err != nil || list.over {
			return Open{}, false, err
		}
		if lines, whole, err = h.firstMonth(account, list, today); err != nil {
			return Open{}, false, err
		}
		if !list.ends.IsZero() {
			break
		}
	}
	if len(lines) == 0 {
		return Open{}, false, nil
	}
	at := today
	if i := slices.IndexFunc(lines, func(l Line) bool { return !l.early(today) }); i >= 0 {
		at = later(lines[i].Day, today)
	}
	out := Open{On: lines[len(lines)-1].Day, At: at, Day: h.rhythm(account, lines[0].Day), Lines: lines}
	out.Due = bills.NextDue(out.Day, dateutil.MonthStart(out.At))
	next, _ := Next(account, today)
	out.MoreMonths = max(0, Months(next, out.Due))
	if account.IsInstallment() {
		if err := h.booked(account, &out); err != nil {
			return Open{}, false, err
		}
	}
	// What the lines take off the debt, against what a whole payment does.
	var err error
	out.Ahead, err = money.Sub(max(0, each.Amount-Includes(account)), whole-out.Includes)
	return out, true, err
}

// early says that the app is going to book a line on a day in an earlier month.
func (l Line) early(today time.Time) bool { return l.way.day.Before(dateutil.MonthStart(today)) }

// firstMonth returns the open due dates of a list that have to be paid in the calendar month of the first of them, those
// that are late today, and what they ask for whatever is owed. Those that the app books in earlier months come before them.
func (h Household) firstMonth(account domain.Account, list asked, today time.Time) (lines []Line, whole int64, err error) {
	month := time.Time{}
	for i, bill := range list.bills {
		pays, known, err := h.in(bill.Amount, account.Currency)
		if err != nil {
			return nil, 0, err
		}
		if !known || pays.Amount <= 0 {
			continue
		}
		line := Line{Day: dateutil.CalendarDayUTC(bill.DueDate), Amount: pays.Amount}
		if line.way, err = h.planned(bill); err != nil {
			return nil, 0, err
		}
		line.way.last = slices.Contains(list.last, i)
		if !line.early(today) {
			at := dateutil.MonthStart(line.way.day)
			if month.IsZero() {
				month = at
			}
			if !at.Equal(month) {
				continue
			}
		}
		all, _, err := h.in(list.whole[i], account.Currency)
		if err == nil {
			whole, err = money.Add(whole, all.Amount)
		}
		if err != nil {
			return nil, 0, err
		}
		lines = append(lines, line)
	}
	return lines, whole, nil
}

// rhythm is the day of the month on which the payments after the open ones are due: that of the bill that stands for the
// payment, or else that of the debt.
func (h Household) rhythm(account domain.Account, near time.Time) int {
	item, ok := h.ItemIn(account, near)
	if !ok {
		return account.DueDayOfMonth
	}
	day := 0
	for from := dateutil.MonthStart(near); day < 31 && from.Before(near.AddDate(0, 3, 0)); from = dateutil.AddMonths(from, 1) {
		for _, due := range inMonthOf(item, from) {
			day = max(day, due.Day()) // a month may be too short for it
		}
	}
	return day
}

// booked works out what is booked with the open due dates of a loan when each is paid on its day, or today.
func (h Household) booked(account domain.Account, open *Open) error {
	today := dateutil.CalendarDayUTC(h.Today)
	rows := rowsThrough(h.Rows(account.ID), today)
	book := newReadBook(account, rows, h.now()).AskedBy(&h)
	basePlan, err := h.baseDuePlan(account, rows, true)
	if err != nil {
		return err
	}
	outside := book.paidOutside(rows)
	due := open.Lines[0].Day
	if open.Lines[0].way.itself {
		due = dateutil.CalendarDayUTC(open.Lines[0].way.bill.Named())
	}
	if !outside {
		var err error
		if open.Rates, err = book.ratesForPlan(open.At, due, basePlan); err != nil {
			return err
		}
		open.MoreMonths = len(open.Rates) - 1
	}
	restate := book.byDue() && (!open.Lines[0].way.bill.Scheduled.IsZero() || slices.ContainsFunc(rows, func(r domain.Transaction) bool {
		if month, ok := ShareMonthOf(InterestPrefix, account.ID, r.ID); ok {
			return !dateutil.CalendarDayUTC(r.Date).Before(open.At) || month >= MonthOf(due)
		}
		return book.IsPayment(&r) && !dateutil.CalendarDayUTC(r.Date).Before(open.At)
	}))
	if !restate && !hasIncluded(account) && len(open.Lines) < 2 && !slices.ContainsFunc(open.Lines, func(l Line) bool { return l.way.day.Before(today) }) {
		return nil
	}
	interest := int64(0)
	plan := basePlan
	for i := range open.Lines {
		line := &open.Lines[i]
		var err error
		if rows, plan, line.Includes, line.Interest, err = h.bookedWithPlan(account, rows, line.way, line.Amount, i, plan); err != nil {
			return err
		}
		h = h.after(line.way)
		open.Includes, interest = open.Includes+line.Includes, interest+line.Interest
	}
	if !outside {
		open.Interest = &interest
	}
	return nil
}

// bookedWith returns the entries of a loan once an amount is paid, and how much more they hold then for taxes and
// insurance and for interest. Interest that was booked before can become less, when an older entry for taxes moves to that day.
func (h Household) bookedWith(account domain.Account, rows []domain.Transaction, way planned, amount int64, n int) (after []domain.Transaction, taxes, interest int64, err error) {
	after, _, taxes, interest, err = h.bookedWithPlan(account, rows, way, amount, n, nil)
	return after, taxes, interest, err
}

func (h Household) bookedWithPlan(account domain.Account, rows []domain.Transaction, way planned, amount int64, n int, beforePlan *duePlan) (after []domain.Transaction, nextPlan *duePlan, taxes, interest int64, err error) {
	if after, nextPlan, _, err = h.payingWithPlan(account, rows, way, amount, n, beforePlan); err != nil {
		return nil, nil, 0, 0, err
	}
	b := newReadBook(account, nil, h.now())
	for sign, list := range map[int64][]domain.Transaction{1: after, -1: rows} {
		for _, row := range list {
			switch {
			case strings.HasPrefix(row.ID, IncludedPrefix+account.ID+"-"):
				taxes -= sign * b.Stated(row)
			case strings.HasPrefix(row.ID, InterestPrefix+account.ID+"-"):
				interest -= sign * b.Stated(row)
			}
		}
	}
	return after, nextPlan, taxes, interest, nil
}

// DuePart is one payment of a month of a schedule.
type DuePart struct {
	Day                  time.Time
	Paid, Interest, Left int64
}

// Opened splits the first month of a schedule over the due dates that are open in it, each with its own amount. The
// interest is booked with the first payment, or as the lines say, and what is paid on top goes with the last one.
func (t Terms) Opened(paid, interest, left int64) []DuePart {
	if len(t.Lines) < 2 {
		day := t.On
		if day.IsZero() {
			day = t.First
		}
		return []DuePart{{day, paid, interest, left}}
	}
	var out []DuePart
	owed := left + paid - interest
	for i, line := range t.Lines {
		with := line.Interest
		if !t.booked && i == 0 {
			with = interest
		}
		owed += with
		pays := min(owed, line.Toward())
		if i == len(t.Lines)-1 {
			pays = paid
		}
		if i > 0 && owed <= 0 {
			break
		}
		owed -= pays
		paid -= pays
		out = append(out, DuePart{Day: line.Day, Paid: pays, Interest: with, Left: owed})
	}
	return out
}
