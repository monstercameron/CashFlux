// SPDX-License-Identifier: MIT

package recurring

import (
	"strconv"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
)

// monthDayNames are the names of the two fields. The kernel reports a problem with the days by the first.
var monthDayNames = [2]string{"monthDays", "monthDays2"}

// monthDay asks for one of the two days of an item that comes twice a month. The next date moves along when
// it is on neither day any more.
func monthDay(m *validate.TypedForm[draft], which int, today time.Time) widgets.FormField[draft] {
	from, until := 1, 27
	field := widgets.Field{
		Name: monthDayNames[which], Label: kit.Msg("web.recurring.form.day.first"),
		Hidden: func(t *rx.Track, _ func(string) string) bool { return m.Value(t).Cadence != twiceAMonth },
	}
	if which == 1 {
		from, until = 2, recurring.LastDayOfMonth
		field.Label, field.Help = kit.Msg("web.recurring.form.day.second"), kit.Msg("web.recurring.form.day.help")
	}
	var days []kit.Option
	for day := from; day <= until; day++ {
		label := kit.Lit(strconv.Itoa(day))
		if day == recurring.LastDayOfMonth {
			label = kit.Msg("web.recurring.form.day.last")
		}
		days = append(days, kit.Option{Value: strconv.Itoa(day), Label: label})
	}
	return selectInput(m, field, func(d draft) string { return strconv.Itoa(d.MonthDays[which]) }, func(d *draft, v string) {
		if day, err := strconv.Atoi(v); err == nil && day != d.MonthDays[which] {
			d.chooseDay(which, day, today)
		}
	}, days)
}

// chooseDay sets one of the two days. Two equal ones stay as they are for the kernel to refuse.
func (d *draft) chooseDay(which, day int, today time.Time) {
	d.MonthDays[which], d.DaysChosen = day, true
	if days, ok := recurring.MonthDaysOf(d.MonthDays[0], d.MonthDays[1]); ok && !days.Have(d.NextDue) {
		d.NextDue = days.OnOrAfter(today)
	}
}

// followNext keeps the two days on the next date until somebody chooses them.
func (d *draft) followNext() {
	if d.Cadence != twiceAMonth || d.NextDue.IsZero() || d.DaysChosen {
		return
	}
	days := recurring.MonthDaysAround(d.NextDue.Day())
	d.MonthDays[0], d.MonthDays[1] = days.Days()
}
