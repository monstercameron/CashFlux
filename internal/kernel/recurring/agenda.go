// SPDX-License-Identifier: MIT

package recurring

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// longestAgenda bounds how many days an agenda may have, and how far ahead it may end.
const longestAgenda = 800

func (b records) agenda(r kernel.Reader, view View) (Agenda, error) {
	from, to := dateutil.CalendarDayUTC(view.From), dateutil.CalendarDayUTC(view.To)
	if view == (View{}) {
		from = time.Date(b.today.Year(), b.today.Month(), 1, 0, 0, 0, 0, time.UTC)
		to = from.AddDate(0, 1, -1)
	}
	if latest := b.today.AddDate(0, 0, longestAgenda); to.Before(from) || to.After(latest) || !to.Before(from.AddDate(0, 0, longestAgenda)) {
		return Agenda{}, problem("to", ProblemRange)
	}
	out := Agenda{From: from, To: to}
	var err error
	if out.Dues, err = b.dues(from, to); err != nil {
		return Agenda{}, err
	}
	var ahead []Due
	for _, d := range out.Dues {
		if d.State == Open || d.State == Overdue && d.BillID != "" {
			ahead = append(ahead, d)
		}
	}
	if out.ToCome, out.ToPay, err = b.sums(ahead); err != nil || to.Before(b.today) {
		return out, err
	}
	forecast, err := b.forecast(r, to)
	for _, day := range forecast.Days {
		if !day.Day.Before(from) {
			out.Days = append(out.Days, day)
		}
	}
	return out, err
}
