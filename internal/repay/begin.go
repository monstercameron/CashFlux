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
}

// Toward is what a line pays of the interest and the debt.
func (l Line) Toward() int64 { return l.Amount - l.Includes }

// searched is how many times Begin looks further ahead for an open due date, three months each time.
const searched = 40

// Begin returns where the payments on a debt go on, and false when no due date of it is open, or it asks for no payment
// by itself. That is the oldest open due date of all its bills, late or not, and what has to be paid in the same calendar
// month: interest is booked once in it. After it the debt goes on with each, from EachMonth, every month. Bills, Home and
// Credit list the same due dates with the same amounts, so no page names another payment as the next one.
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
	out := Open{On: lines[len(lines)-1].Day, At: later(lines[0].Day, today), Day: h.rhythm(account, lines[0].Day), Lines: lines}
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

// firstMonth returns the open due dates of a list that have to be paid in the calendar month of the first of them, those
// that are late today, and what they ask for whatever is owed.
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
		at := dateutil.MonthStart(later(bill.DueDate, today))
		if month.IsZero() {
			month = at
		}
		if !at.Equal(month) {
			continue
		}
		all, _, err := h.in(list.whole[i], account.Currency)
		if err == nil {
			whole, err = money.Add(whole, all.Amount)
		}
		if err != nil {
			return nil, 0, err
		}
		lines = append(lines, Line{Day: dateutil.CalendarDayUTC(bill.DueDate), Amount: pays.Amount})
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
	rows := slices.DeleteFunc(slices.Clone(h.Rows(account.ID)), func(row domain.Transaction) bool {
		return dateutil.CalendarDayUTC(row.Date).After(today)
	})
	if book := NewBook(account, rows, h.now()); !book.paidOutside(rows) {
		months, err := book.MonthsOn(open.At)
		if err != nil {
			return err
		}
		open.MoreMonths = months - 1
	}
	if !hasIncluded(account) {
		return nil
	}
	taxes := func(rows []domain.Transaction) (sum int64) {
		b := NewBook(account, nil, h.now())
		for _, row := range rows {
			if strings.HasPrefix(row.ID, IncludedPrefix+account.ID+"-") {
				sum -= b.Stated(row)
			}
		}
		return sum
	}
	for i := range open.Lines {
		line := &open.Lines[i]
		after, _, err := h.paying(account, rows, later(line.Day, today), line.Amount, i)
		if err != nil {
			return err
		}
		line.Includes = taxes(after) - taxes(rows)
		open.Includes += line.Includes
		rows = after
	}
	return nil
}

// DuePart is one payment of a month of a schedule.
type DuePart struct {
	Day                  time.Time
	Paid, Interest, Left int64
}

// Opened splits the first month of a schedule over the due dates that are open in it, each with its own amount. The
// interest is booked with the first payment, and what is paid on top goes with the last one.
func (t Terms) Opened(paid, interest, left int64) []DuePart {
	if len(t.Lines) < 2 {
		day := t.On
		if day.IsZero() {
			day = t.First
		}
		return []DuePart{{day, paid, interest, left}}
	}
	var out []DuePart
	owed := left + paid // with the interest
	for i, line := range t.Lines {
		pays := min(paid, line.Toward())
		if i == len(t.Lines)-1 {
			pays = paid
		}
		if i > 0 && pays <= 0 {
			break
		}
		owed -= pays
		paid -= pays
		out = append(out, DuePart{Day: line.Day, Paid: pays, Left: owed})
	}
	out[0].Interest = interest
	return out
}
