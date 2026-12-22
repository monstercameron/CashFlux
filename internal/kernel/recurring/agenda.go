// SPDX-License-Identifier: MIT

package recurring

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
)

// longestAgenda bounds how many days an agenda may have, and how far ahead it may end.
const longestAgenda = 800

func (b records) agenda(view View) (Agenda, error) {
	from, to := dateutil.CalendarDayUTC(view.From), dateutil.CalendarDayUTC(view.To)
	if view == (View{}) {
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
	out.Dues = b.ours(listed)
	var ahead []dues.Due
	for _, d := range listed {
		if !d.OutsideCash && (d.State == Open || d.State == Entered || d.State == Overdue && d.BillID != "") {
			ahead = append(ahead, d)
		}
	}
	if out.ToCome, out.ToPay, err = b.Sums(ahead); err != nil || to.Before(b.Today) {
		return out, err
	}
	forecast, err := b.Forecast(to)
	for _, day := range forecast.Days {
		if !day.Day.Before(from) {
			out.Days = append(out.Days, day)
		}
	}
	return out, err
}

// listed returns every due date of some days, and what is entered for a later one. A due date that is
// paid by what is entered is one line: the payment, because that is when the money moves.
func (b records) listed(from, to time.Time) ([]dues.Due, error) {
	entered, err := b.Listed(to)
	if err != nil {
		return nil, err
	}
	entered = slices.DeleteFunc(entered, func(d dues.Due) bool { return d.State != Entered || d.Day.Before(from) })
	all, err := b.Between(from, to)
	if err != nil {
		return nil, err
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
