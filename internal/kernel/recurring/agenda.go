// SPDX-License-Identifier: MIT

package recurring

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/money"
)

// longestAgenda bounds how many days an agenda may have, and how far ahead it may end.
const longestAgenda = 800

func (b register) agenda() (Agenda, error) {
	from, to := dateutil.CalendarDayUTC(b.view.From), dateutil.CalendarDayUTC(b.view.To)
	if b.view.From.IsZero() && b.view.To.IsZero() {
		from = time.Date(b.Today.Year(), b.Today.Month(), 1, 0, 0, 0, 0, time.UTC)
		to = from.AddDate(0, 1, -1)
	}
	if latest := b.Today.AddDate(0, 0, longestAgenda); to.Before(from) || to.After(latest) || !to.Before(from.AddDate(0, 0, longestAgenda)) {
		return Agenda{}, problem("to", ProblemRange)
	}
	out := Agenda{From: from, To: to}
	listed, err := b.listed(from, to)
	if err != nil {
		return Agenda{}, err
	}
	var f dues.Forecast
	if !to.Before(b.Today) {
		if f, err = b.Forecast(to); err != nil {
			return Agenda{}, err
		}
	}
	if out.Dues, err = b.rows(listed, f); err != nil {
		return Agenda{}, err
	}
	var ahead []dues.Due
	for _, d := range out.Dues {
		if d.OutsideCash && (d.State == Open || d.State == Overdue || d.State == Entered) {
			out.OutsideCashCount++
		}
		if !d.OutsideCash && (d.State == Open || d.State == Entered || d.State == Waiting || d.State == Overdue && d.BillID != "") {
			ahead = append(ahead, d.Due)
		}
	}
	if out.ToCome, out.ToPay, err = b.Sums(ahead); err != nil {
		return Agenda{}, err
	}
	for _, day := range f.Days {
		if !day.Day.Before(from) {
			out.Days = append(out.Days, day)
		}
	}
	out.ByDay = byDay(from, to, out.Dues, b.left(f))
	return out, nil
}

// byDay gives every day its dues and what is left at its end.
func byDay(from, to time.Time, rows []Due, left map[time.Time]*money.Money) []AgendaDay {
	var out []AgendaDay
	next := 0
	for day := from; !day.After(to); day = day.AddDate(0, 0, 1) {
		start := next
		for next < len(rows) && !rows[next].Day.After(day) {
			next++
		}
		out = append(out, AgendaDay{Day: day, Dues: rows[start:next:next], Balance: left[day]})
	}
	return out
}

// listed returns every due date of some days, and what is entered for a later one. A due date that is
// paid by what is entered is one line: the payment, because that is when the money moves. What a transfer that is
// entered for an earlier day leaves of a bill for a debt is all that this one asks for.
func (b records) listed(from, to time.Time) ([]dues.Due, error) {
	ahead, err := b.Listed(to)
	if err != nil {
		return nil, err
	}
	entered := slices.DeleteFunc(slices.Clone(ahead), func(d dues.Due) bool { return d.State != Entered || d.Day.Before(from) })
	all, err := b.Between(from, to)
	if err != nil {
		return nil, err
	}
	all = slices.DeleteFunc(all, func(d dues.Due) bool {
		return d.State == Open && b.DebtOf(d) != "" && !slices.ContainsFunc(ahead, func(a dues.Due) bool { return sameDate(a, d) })
	})
	for i, d := range all {
		if at := slices.IndexFunc(ahead, func(a dues.Due) bool { return d.State == Open && b.DebtOf(d) != "" && sameDate(a, d) }); at >= 0 {
			all[i].Amount, all[i].Value = ahead[at].Amount, ahead[at].Value
		}
	}
	all = slices.DeleteFunc(all, func(d dues.Due) bool {
		at := slices.IndexFunc(entered, func(e dues.Due) bool { return e.TransactionID == d.TransactionID })
		if at < 0 {
			return false
		}
		entered[at].ItemID, entered[at].DebtID, entered[at].Name = d.ItemID, d.DebtID, d.Name
		return true
	})
	all = append(all, entered...)
	slices.SortStableFunc(all, func(a, b dues.Due) int { return a.Day.Compare(b.Day) })
	return all, nil
}

// sameDate reports whether two lines are one due date of a bill.
func sameDate(a, b dues.Due) bool { return a.BillID == b.BillID && a.Named().Equal(b.Named()) }
