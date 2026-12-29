// SPDX-License-Identifier: MIT

package smoothing

import (
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Fund is what budgets put aside for one bill that is spread over months, day by day, worked out from what the bill was
// at each time. It is never stored. From the first day of a bill to its last, what is put aside, less what became free,
// and what its payments cost more than the bill asked for, are together exactly what was paid.
type Fund struct {
	bill     domain.Recurring
	versions domain.BillVersions
	worth    Worth
	parts    []part
}

// Worth returns an amount in the smallest units of the currency in which a fund is counted, above zero.
type Worth func(money.Money) (int64, error)

// part is an amount that belongs to some days.
type part struct {
	// first is the first of the days over which the amount is spread, and days how many they are. The part has it only
	// until a day before which something changed.
	first, until time.Time
	days         int64
	amount       int64
	// every is set for a steady part: amount is then the whole bill, which SetAside spreads.
	every domain.RecurringCadence
	freed bool
	bill  domain.Recurring
}

// Aside is what some days put aside for a bill, and what became free in them. Freed is below zero when something was
// paid in advance that will not be put aside any more: it is spent then.
type Aside struct{ Amount, Freed int64 }

// farAhead is how many years after the days that are asked about a fund still knows.
const farAhead = 2

// FundOf works out what is put aside for a bill until a day, and at least a year longer.
func FundOf(bill domain.Recurring, until time.Time, worth Worth) (Fund, error) {
	f := Fund{bill: bill, versions: bill.Versions(), worth: worth}
	w := walk{Fund: &f, held: map[time.Time]int64{}, end: Horizon(until)}
	from := w.begins()
	for i, v := range f.versions {
		to := w.end
		if !v.Until.IsZero() {
			to = v.Until.AddDate(0, 0, 1)
		}
		if err := w.version(i, from, to); err != nil {
			return Fund{}, fmt.Errorf("recurring %q set-aside: %w", bill.ID, err)
		}
		from = to
	}
	return f, nil
}

// begins returns the first day that counts. The month in which an older bill was added has its whole part, as it always had.
func (w walk) begins() time.Time {
	first := w.versions[0]
	switch {
	case first.Steady || !first.Spread:
		return dateutil.MonthStart(w.bill.CreatedAt)
	case w.bill.CreatedAt.IsZero():
		return dateutil.MonthStart(first.First).AddDate(0, 1-first.Cadence.Months(), 0)
	}
	return dateutil.CalendarDayUTC(w.bill.CreatedAt)
}

// Horizon returns the day until which a fund that is asked for until a day is known.
func Horizon(until time.Time) time.Time {
	return time.Date(until.Year()+farAhead, 1, 1, 0, 0, 0, 0, time.UTC)
}

// In returns what the days from start to before end put aside, of the time in which counts says yes to the bill as it
// was. Nil counts all of it.
func (f Fund) In(start, end time.Time, counts func(domain.Recurring) bool) (Aside, error) {
	start, end = dateutil.CalendarDayUTC(start), dateutil.CalendarDayUTC(end)
	var out Aside
	for _, p := range f.parts {
		if !p.first.Before(end) || !start.Before(p.until) || counts != nil && !counts(p.bill) {
			continue
		}
		amount, err := p.in(start, end)
		if err != nil {
			return Aside{}, err
		}
		to := &out.Amount
		if p.freed {
			to = &out.Freed
		}
		if *to, err = money.Add(*to, amount); err != nil {
			return Aside{}, err
		}
	}
	if out.Amount < 0 { // days that only take back what those before them put aside
		freed, err := money.Sub(out.Freed, out.Amount)
		return Aside{Freed: freed}, err
	}
	return out, nil
}

func (p part) in(start, end time.Time) (int64, error) {
	if start.Before(p.first) {
		start = p.first
	}
	if end.After(p.until) {
		end = p.until
	}
	if !start.Before(end) {
		return 0, nil
	}
	if p.every != "" {
		aside, err := SetAside(money.New(p.amount, ""), p.every, start, end)
		return aside.Amount, err
	}
	return shareOfDays(p.amount, p.days, daysBetween(p.first, start), daysBetween(p.first, end))
}

func daysBetween(from, to time.Time) int64 { return int64(to.Sub(from) / (24 * time.Hour)) }

// Asked returns what the bill asked for on a due day that money was put aside for, and the bill as it was then. A payment
// for such a day is spent only as far as it is more than that, and leaves the rest free when it is less.
func (f Fund) Asked(on time.Time) (asked int64, bill domain.Recurring, ok bool, err error) {
	on = dateutil.CalendarDayUTC(on)
	i, ok := f.versions.OwnerOf(on)
	if !ok || f.versions[i].Steady && on.Before(dateutil.MonthStart(f.bill.CreatedAt)) {
		return 0, f.bill, false, nil
	}
	asked, err = f.worth(f.bill.AmountIn(f.versions[i], on))
	return asked, f.bill.ForHistoryOn(on), true, err
}

// Has reports whether money was put aside for a due day.
func (f Fund) Has(on time.Time) bool {
	_, ok := f.versions.OwnerOf(on)
	return ok
}

// Due returns the due days from start to before end that money was put aside for.
func (f Fund) Due(start, end time.Time) []time.Time {
	var out []time.Time
	for i, v := range f.versions {
		for _, on := range v.Dues(start, end.AddDate(0, 0, -1)) {
			if at, ok := f.versions.OwnerOf(on); ok && at == i {
				out = append(out, on)
			}
		}
	}
	slices.SortFunc(out, time.Time.Compare)
	return out
}

// walk goes through the versions of a bill, month by month.
type walk struct {
	*Fund
	end time.Time
	// saved is what was put aside when the month began, and back what a change in this month let go of.
	saved, back int64
	// had is what the days of this month before the version have counted, and holder the bill to which that belongs.
	had    figures
	holder domain.Recurring
	// held is what was asked for on the due days from this month on that count to versions that are over.
	held map[time.Time]int64
}

// version adds the days of one version, from one day to before another.
func (w *walk) version(i int, from, to time.Time) error {
	v := w.versions[i]
	if v.Steady && v.Spread { // before there was a history only the prices of a bill were kept
		for _, past := range w.bill.PastAmounts {
			until := dateutil.CalendarDayUTC(past.Until).AddDate(0, 0, 1)
			if !from.Before(until) || !until.Before(to) {
				continue
			}
			then := v
			then.Amount = w.bill.AmountIn(v, until.AddDate(0, 0, -1))
			if err := w.days(i, then, from, until); err != nil {
				return err
			}
			from = until
		}
	}
	if err := w.days(i, v, from, to); err != nil || v.Until.IsZero() {
		return err
	}
	return w.settle(i, dateutil.MonthStart(to))
}

// days adds the days from one to before another, on which nothing changes.
func (w *walk) days(i int, v domain.BillVersion, from, to time.Time) error {
	if to.After(w.end) {
		to = w.end
	}
	for from.Before(to) {
		if from.Day() == 1 && w.back == 0 {
			if !v.Spread && w.saved == 0 && len(w.held) == 0 {
				return nil // nothing is left, and nothing comes
			}
			// A bill that has what a steady one would have stays one while nothing changes, so its months need no look.
			if steady, asked, err := w.steady(i, v, from); err != nil {
				return err
			} else if steady {
				return w.goOn(v, asked, from, to)
			}
		}
		if err := w.month(i, v, from, to); err != nil {
			return err
		}
		from = dateutil.MonthStart(from).AddDate(0, 1, 0)
	}
	return nil
}

// steady reports whether a bill puts the same part aside every month from the first day of one on, and what it asks for.
func (w *walk) steady(i int, v domain.BillVersion, first time.Time) (bool, int64, error) {
	if !v.Spread {
		return false, 0, nil
	}
	asked, err := w.worth(v.Amount)
	if err != nil || v.Steady {
		return err == nil, asked, err
	}
	on := w.own(i, v, first)
	if on.IsZero() || len(w.held) > 0 || dateutil.MonthsBetween(first, on) >= v.Cadence.Months() {
		return false, 0, nil
	}
	before, _, err := putBy(asked, v.Cadence, on, first)
	return before == w.saved, asked, err
}

// goOn adds the days of a steady bill.
func (w *walk) goOn(v domain.BillVersion, asked int64, from, to time.Time) error {
	bill := w.bill.As(v)
	w.parts = append(w.parts, part{first: from, until: to, amount: asked, every: v.Cadence, bill: bill})
	last := dateutil.MonthStart(to)
	begins, on := from, steadyDue(v, last)
	if cycle := dateutil.MonthStart(on).AddDate(0, 1-v.Cadence.Months(), 0); on.IsZero() {
		begins, w.saved = last, 0 // it is never due, so nothing waits for it
	} else if !cycle.Before(from) {
		begins, w.saved = cycle, 0
	}
	saved, err := SetAside(money.New(asked, ""), v.Cadence, begins, last)
	if err == nil {
		w.saved, err = money.Add(w.saved, saved.Amount)
	}
	if err != nil {
		return err
	}
	had, err := SetAside(money.New(asked, ""), v.Cadence, last, to)
	w.had, w.holder = figures{aside: had.Amount}, bill
	return err
}

// steadyDue returns the first due day of a version from a day on, however far that is before its first one, or no day.
func steadyDue(v domain.BillVersion, from time.Time) time.Time {
	v.Steady, v.Until = true, time.Time{}
	if dues := v.Dues(from, from.AddDate(0, v.Cadence.Months()+1, 0)); len(dues) > 0 {
		return dues[0]
	}
	return time.Time{}
}

// month adds the days of one month from a day on, as if the version held until its end, and leaves out those from another
// one on.
func (w *walk) month(i int, v domain.BillVersion, from, to time.Time) error {
	first := dateutil.MonthStart(from)
	next := first.AddDate(0, 1, 0)
	now, saved, err := w.count(i, v, first)
	if err != nil {
		return err
	}
	if to.After(next) {
		to = next
	}
	if err := w.lay(w.bill.As(v), now, from, next, to); err != nil || to.Before(next) {
		return err
	}
	w.saved, w.back, w.had = saved, 0, figures{}
	maps.DeleteFunc(w.held, func(on time.Time, _ int64) bool { return !v.Spread || on.Before(next) }) // a stop settles all
	return nil
}

// count returns what a month counts when the version holds at its end, and what is put aside then.
func (w *walk) count(i int, v domain.BillVersion, first time.Time) (now figures, saved int64, err error) {
	if !v.Steady || !v.Spread {
		asks, err := w.asks(i, v, first)
		if err != nil {
			return now, 0, err
		}
		return asks.step(w.saved)
	}
	next := first.AddDate(0, 1, 0)
	asked, err := w.worth(v.Amount)
	if err != nil {
		return now, 0, err
	}
	aside, err := SetAside(money.New(asked, ""), v.Cadence, first, next)
	if now.aside = aside.Amount; err != nil {
		return now, 0, err
	}
	if on := steadyDue(v, first); !on.IsZero() && on.Before(next) {
		return now, 0, nil // its bill takes it
	}
	saved, err = money.Add(w.saved, now.aside)
	return now, saved, err
}

// lay spreads what a month still has to count over its days from one day on, and keeps those before another one.
func (w *walk) lay(bill domain.Recurring, now figures, from, next, until time.Time) error {
	if w.had.aside != 0 && (bill.CategoryID != w.holder.CategoryID || bill.AccountID != w.holder.AccountID) {
		// The whole month belongs to where the bill is now. What the days before had moves there on the day of the change.
		w.add(w.holder, false, -w.had.aside, from, 1, until)
		w.add(bill, false, w.had.aside, from, 1, until)
	}
	w.holder = bill
	rest, err := money.Sub(now.aside, w.had.aside)
	if err != nil {
		return err
	}
	days := daysBetween(from, next)
	if rest < 0 {
		days = 1
	}
	w.add(bill, false, rest, from, days, until)
	kept, err := shareOfDays(rest, days, 0, min(days, daysBetween(from, until)))
	if err == nil {
		w.had.aside, err = money.Add(w.had.aside, kept)
	}
	if err != nil {
		return err
	}
	rest, err = money.Sub(now.freed, w.had.freed)
	w.add(bill, true, rest, from, 1, until)
	w.had.freed = now.freed
	return err
}

func (w *walk) add(bill domain.Recurring, freed bool, amount int64, first time.Time, days int64, until time.Time) {
	if last := first.AddDate(0, 0, int(days)); last.Before(until) {
		until = last
	}
	if amount != 0 && first.Before(until) {
		w.parts = append(w.parts, part{first: first, until: until, days: days, amount: amount, freed: freed, bill: bill})
	}
}

// asks returns what a month asks of the fund when the version holds at its end.
func (w *walk) asks(i int, v domain.BillVersion, first time.Time) (month, error) {
	out := month{back: w.back, stops: !v.Spread}
	next := first.AddDate(0, 1, 0)
	then := maps.Clone(w.held)
	own := w.own(i, v, first)
	var asked int64
	if !own.IsZero() {
		var err error
		if asked, err = w.worth(v.Amount); err != nil {
			return out, err
		}
		if then == nil {
			then = map[time.Time]int64{}
		}
		then[own] = asked
	}
	var soonest time.Time
	for _, on := range slices.SortedFunc(maps.Keys(then), time.Time.Compare) {
		var to *int64
		switch {
		case on.Before(next):
			to = &out.due
		case out.stops:
			to = &out.ahead
		case soonest.IsZero() || dateutil.MonthsBetween(soonest, on) == 0:
			soonest, to = on, &out.next
		default:
			continue
		}
		var err error
		if *to, err = money.Add(*to, then[on]); err != nil {
			return out, err
		}
	}
	if soonest.IsZero() {
		return out, nil
	}
	out.left = int64(dateutil.MonthsBetween(first, soonest)) + 1
	if soonest.Equal(own) && out.next == asked && out.left <= int64(v.Cadence.Months()) {
		before, after, err := putBy(asked, v.Cadence, own, first)
		out.steady = &[2]int64{before, after}
		return out, err
	}
	return out, nil
}

// putBy returns what a steady bill that is due in one month has put aside when another begins, and when that ends.
func putBy(asked int64, every domain.RecurringCadence, on, first time.Time) (before, after int64, err error) {
	begins := dateutil.MonthStart(on).AddDate(0, 1-every.Months(), 0)
	saved, err := SetAside(money.New(asked, ""), every, begins, first)
	if err != nil {
		return 0, 0, err
	}
	part, err := SetAside(money.New(asked, ""), every, first, first.AddDate(0, 1, 0))
	if err != nil {
		return 0, 0, err
	}
	after, err = money.Add(saved.Amount, part.Amount)
	return saved.Amount, after, err
}

// own returns the first due day of a version from a day on that no older version has, or no day.
func (w *walk) own(i int, v domain.BillVersion, from time.Time) time.Time {
	v.Until, v.LetGo, v.Full = time.Time{}, nil, nil // as if it held on
	if from.Before(v.First) {
		from = v.First
	}
	for _, on := range v.Dues(from, from.AddDate(farAhead+1, 0, 0)) {
		// The version itself has it unless an older one does, or it was paid before money was put aside for it.
		if at, ok := append(slices.Clip(w.versions[:i]), v).OwnerOf(on); ok && at == i {
			return on
		}
	}
	return time.Time{}
}

// settle carries over what the change that ended a version leaves for the month of the change: the due days that go on
// counting to the version, and what it let go of.
func (w *walk) settle(i int, first time.Time) error {
	v := w.versions[i]
	if v.Unrecorded {
		w.saved = 0
		return nil
	}
	for _, on := range v.LetGo {
		delete(w.held, on)
		at, older := w.versions[:i].OwnerOf(on)
		if !older {
			at = i
		}
		asked, err := w.worth(w.bill.AmountIn(w.versions[at], on))
		if err == nil && on.Before(first) {
			w.back, err = money.Add(w.back, asked)
		}
		if err != nil {
			return err
		}
	}
	for _, on := range v.Dues(first, v.Through) {
		if at, ok := w.versions[:i+1].OwnerOf(on); ok && at == i {
			asked, err := w.worth(w.bill.AmountIn(v, on))
			if err != nil {
				return err
			}
			w.held[on] = asked
		}
	}
	return nil
}
