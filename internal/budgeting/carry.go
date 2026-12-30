// SPDX-License-Identifier: MIT

package budgeting

import (
	"maps"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// carriedThen returns how a budget carried money over in the period that begins on a day, when it stopped to do so after
// that. ended is true for a day before such a stop, also when the budget did not carry over yet on it.
func carriedThen(b domain.Budget, start time.Time) (was domain.CarriedOver, carried, ended bool) {
	key, next := start.Format(time.DateOnly), ""
	for until := range b.CarriedUntil {
		if until > key && (next == "" || until < next) {
			next = until
		}
	}
	if next == "" {
		return domain.CarriedOver{}, false, false
	}
	was = b.CarriedUntil[next]
	return was, was.Since.Format(time.DateOnly) <= key, true
}

// carriedAt returns how a budget carried money over in [start, end) as seen from viewDay.
// When a stop entry records EffectiveMonth, periods ending by EffectiveMonth keep carrying,
// while periods overlapping EffectiveMonth carry only when viewed in an earlier month.
func carriedAt(b domain.Budget, start, end, viewDay time.Time) (was domain.CarriedOver, carried, ended bool) {
	key, next := start.Format(time.DateOnly), ""
	var viewMonth time.Time
	if !viewDay.IsZero() {
		viewMonth = dateutil.MonthStart(dateutil.DayStart(viewDay))
	}
	for until, entry := range b.CarriedUntil {
		if until > key && (next == "" || until < next) {
			next = until
		}
		if until == key && !entry.EffectiveMonth.IsZero() && !viewMonth.IsZero() {
			eff := dateutil.MonthStart(dateutil.DayStart(entry.EffectiveMonth))
			if end.After(eff) && viewMonth.Before(eff) {
				return entry, entry.Since.Before(end), true
			}
		}
	}
	if next == "" {
		return domain.CarriedOver{}, false, false
	}
	was = b.CarriedUntil[next]
	return was, was.Since.Before(end), true
}

// CarriesOn reports whether what is left in the period of a budget with a day, or missing from it, stays in the budget:
// Carries says it of today, and the past keeps what it was. Each figure of a period asks here.
func (in ViewInput) CarriesOn(b domain.Budget, day time.Time) bool {
	start, end := RangeOn(b, day, in.Period.WeekStart, in.Period.PayCycleAnchor)
	viewDay := in.Period.Anchor
	if viewDay.IsZero() {
		viewDay = day
	}
	if _, carried, ended := carriedAt(b, start, end, viewDay); ended {
		return carried
	}
	return in.Carries(b) && b.RolloverStart.Before(end) // From before it began to, nothing stayed in it.
}

// viewBeforeMonth reports whether viewDay (or fallback when zero) is in a month before effectiveMonth.
func viewBeforeMonth(viewDay, fallback, effectiveMonth time.Time) bool {
	if viewDay.IsZero() {
		viewDay = fallback
	}
	if viewDay.IsZero() {
		return false
	}
	return dateutil.MonthStart(dateutil.DayStart(viewDay)).Before(dateutil.MonthStart(dateutil.DayStart(effectiveMonth)))
}

// CarriedSince returns the first day of the first period from which a budget that carries over has something in the
// period that begins on current. When nobody recorded it, that is the period before, and assumed is true.
func CarriedSince(b domain.Budget, current time.Time, p ViewPeriod) (first time.Time, assumed bool) {
	first = b.RolloverStart
	if was, ok := b.CarriedUntil[current.Format(time.DateOnly)]; ok && !was.EffectiveMonth.IsZero() && viewBeforeMonth(p.Anchor, current, was.EffectiveMonth) {
		first = was.Since
	} else if was, carried, _ := carriedThen(b, current); carried {
		first = was.Since
	}
	if assumed = first.IsZero(); assumed {
		first, _ = RangeBefore(b, current, p.WeekStart, p.PayCycleAnchor)
	}
	first, _ = RangeOn(b, first, p.WeekStart, p.PayCycleAnchor)
	if first.After(current) {
		first = current
	}
	return first, assumed
}

// carryPeriods is how many periods what is left stays in a budget, in the period that begins on a day. Zero is for good.
func carryPeriods(b domain.Budget, start time.Time) int {
	return carryPeriodsAt(b, start, start)
}

// carryPeriodsAt is carryPeriods as seen from viewDay so a mid-period change with EffectiveMonth keeps
// finished months on the prior cap while later months use the new one.
func carryPeriodsAt(b domain.Budget, start, viewDay time.Time) int {
	if was, ok := b.CarriedUntil[start.Format(time.DateOnly)]; ok && !was.EffectiveMonth.IsZero() && viewBeforeMonth(viewDay, start, was.EffectiveMonth) {
		return was.CapPeriods
	}
	if was, carried, _ := carriedThen(b, start); carried {
		return was.CapPeriods
	}
	return b.RolloverCapPeriods
}

// StopCarry lets a budget carry no more money over from the period that contains day. It writes down how it did until then, so
// that the periods before keep what they had and left. was is the budget before the change.
func StopCarry(b, was domain.Budget, day time.Time, weekStart time.Weekday, payAnchor time.Time) domain.Budget {
	start, _ := RangeOn(b, day, weekStart, payAnchor)
	return carriedLike(b, start, capBefore(was, start), dateutil.MonthStart(dateutil.DayStart(day)))
}

// RestartCarry starts a fresh carry chain from the period containing day while keeping the prior
// chain in CarriedUntil so earlier periods retain their own carry. Used when a carrying saving
// budget switches to spending so saving targets do not leak into spendable carry.
func RestartCarry(b, was domain.Budget, day time.Time, weekStart time.Weekday, payAnchor time.Time) (domain.Budget, error) {
	start, end := RangeOn(b, day, weekStart, payAnchor)
	base, err := BaseInPeriod(b, start, end)
	if err != nil {
		return domain.Budget{}, err
	}
	var eff time.Time
	if month := dateutil.MonthStart(dateutil.DayStart(day)); start.Before(month) {
		eff = month
	}
	b = carriedLike(b, start, capBefore(was, start), eff)
	b.RolloverStart = start
	b.LimitHistory = copyAmounts(b.LimitHistory)
	b.LimitHistory[start.Format(time.DateOnly)] = base.Amount
	return b, nil
}

// CapCarry lets a budget that goes on to carry money over do so for another number of periods, from the one that contains day.
// The periods before keep theirs. was is the budget before the change.
func CapCarry(b, was domain.Budget, day time.Time, weekStart time.Weekday, payAnchor time.Time) domain.Budget {
	start, _ := RangeOn(b, day, weekStart, payAnchor)
	if periods := capBefore(was, start); periods != b.RolloverCapPeriods {
		return carriedLike(b, start, periods, time.Time{})
	}
	prev, had := b.CarriedUntil[start.Format(time.DateOnly)]
	b.CarriedUntil = carriedBefore(b, start) // as it was before a change in this period
	if had && !prev.Since.IsZero() && prev.Since.Before(dateutil.DayStart(b.RolloverStart)) {
		b.CarriedUntil[start.Format(time.DateOnly)] = domain.CarriedOver{Since: prev.Since, CapPeriods: prev.CapPeriods, EffectiveMonth: prev.EffectiveMonth}
	}
	return withoutEmptyCarry(b)
}

// capBefore is for how many periods a budget carried money over before the one that begins on start, also when that changed in
// this one already.
func capBefore(was domain.Budget, start time.Time) int {
	if then, changed := was.CarriedUntil[start.Format(time.DateOnly)]; changed {
		return then.CapPeriods
	}
	return was.RolloverCapPeriods
}

// carriedLike writes down that a budget carried money over for some periods until start, if it did before that
// or if a multi-month period already had finished months before effectiveMonth. When RestartCarry already
// stored an earlier chain at start, keep that chain so same-period edits never erase past periods.
func carriedLike(b domain.Budget, start time.Time, periods int, effectiveMonth time.Time) domain.Budget {
	prev, had := b.CarriedUntil[start.Format(time.DateOnly)]
	b.CarriedUntil = carriedBefore(b, start)
	rs := dateutil.DayStart(b.RolloverStart)
	if had && !prev.Since.IsZero() && prev.Since.Before(rs) {
		eff := effectiveMonth
		if !prev.EffectiveMonth.IsZero() && (eff.IsZero() || prev.EffectiveMonth.Before(eff)) {
			eff = prev.EffectiveMonth
		}
		b.CarriedUntil[start.Format(time.DateOnly)] = domain.CarriedOver{Since: prev.Since, CapPeriods: prev.CapPeriods, EffectiveMonth: eff}
	} else if rs.Before(start) || (!effectiveMonth.IsZero() && start.Before(effectiveMonth) && !rs.After(start)) {
		b.CarriedUntil[start.Format(time.DateOnly)] = domain.CarriedOver{Since: b.RolloverStart, CapPeriods: periods, EffectiveMonth: effectiveMonth}
	}
	return withoutEmptyCarry(b)
}

// resumeCarry returns the day from which a budget carries over that begins to on the first day of a period. When it stopped only in
// this period, it goes on as if it had not, and only another number of periods is written down. When RestartCarry had already moved
// RolloverStart to start (e.g. save -> spend -> StopCarry -> StartCarry in the same period), it keeps the restarted chain at start.
func resumeCarry(b domain.Budget, start time.Time) (domain.Budget, time.Time) {
	was, stopped := b.CarriedUntil[start.Format(time.DateOnly)]
	if !stopped {
		b.CarriedUntil = carriedBefore(b, start)
		return withoutEmptyCarry(b), start
	}
	if !was.EffectiveMonth.IsZero() && len(b.ReleasedCarry) > 0 {
		key := dateutil.MonthStart(dateutil.DayStart(was.EffectiveMonth)).Format(time.DateOnly)
		released := maps.Clone(b.ReleasedCarry)
		delete(released, key)
		if len(released) == 0 {
			released = nil
		}
		b.ReleasedCarry = released
	}
	if !was.Since.IsZero() && was.Since.Before(dateutil.DayStart(b.RolloverStart)) {
		b.CarriedUntil = carriedBefore(b, start)
		var eff time.Time
		if !was.EffectiveMonth.IsZero() && start.Before(dateutil.MonthStart(dateutil.DayStart(was.EffectiveMonth))) {
			eff = was.EffectiveMonth
		}
		b.CarriedUntil[start.Format(time.DateOnly)] = domain.CarriedOver{Since: was.Since, CapPeriods: was.CapPeriods, EffectiveMonth: eff}
		return withoutEmptyCarry(b), start
	}
	if b.RolloverStart = was.Since; was.CapPeriods != b.RolloverCapPeriods {
		return carriedLike(b, start, was.CapPeriods, time.Time{}), was.Since
	}
	b.CarriedUntil = carriedBefore(b, start)
	return withoutEmptyCarry(b), was.Since
}

// carriedBefore returns a copy of what is written down of the time before a day.
func carriedBefore(b domain.Budget, start time.Time) map[string]domain.CarriedOver {
	key, out := start.Format(time.DateOnly), make(map[string]domain.CarriedOver, len(b.CarriedUntil)+1)
	maps.Copy(out, b.CarriedUntil)
	maps.DeleteFunc(out, func(until string, _ domain.CarriedOver) bool { return until >= key })
	return out
}

func withoutEmptyCarry(b domain.Budget) domain.Budget {
	if len(b.CarriedUntil) == 0 {
		b.CarriedUntil = nil
	}
	return b
}
