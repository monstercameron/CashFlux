// SPDX-License-Identifier: MIT

package budgeting

import (
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// RhythmOn returns how often a budget starts again on a day. Before the first recorded change that is what it was
// then, and a budget that never changed has one rhythm for all days. Period of a budget is the one it has for good:
// whoever looks at a day asks here, or takes the whole period from RangeOn.
func RhythmOn(b domain.Budget, day time.Time) domain.Period {
	key, latest, earliest := day.Format(time.DateOnly), "", ""
	for from := range b.PeriodHistory {
		if earliest == "" || from < earliest {
			earliest = from
		}
		if from <= key && from > latest {
			latest = from
		}
	}
	switch {
	case latest != "":
		return b.PeriodHistory[latest]
	case earliest != "":
		return b.PeriodHistory[earliest]
	}
	return b.Period
}

// LatestRhythm returns the day from which the last rhythm holds that a budget has in the days from one to before
// another: the first of them, or that of the change.
func LatestRhythm(b domain.Budget, from, until time.Time) time.Time {
	for _, change := range rhythmChanges(b) {
		if change.Before(until) {
			from = latest(from, change)
		}
	}
	return from
}

// MonthlyIn reports whether a budget has one period in the month of a day, which is the month.
func MonthlyIn(b domain.Budget, day time.Time) bool {
	month := dateutil.MonthStart(day)
	return RhythmOn(b, day) == domain.PeriodMonthly && !LatestRhythm(b, month, dateutil.AddMonths(month, 1)).After(month)
}

// WithRhythmOf returns a budget as if it had always had the rhythm and the weeks of a day. An amount for one period is compared
// with periods of the same length, also when the budget had others then.
func WithRhythmOf(b domain.Budget, day time.Time) domain.Budget {
	b.Period, b.PeriodHistory = RhythmOn(b, day), nil
	if len(b.GridHistory) > 1 {
		b.GridHistory = map[string]Grid{day.Format(time.DateOnly): gridOn(b, day, Grid{})}
	}
	return b
}

// RangeOn returns the period of a budget with a day. The one that ran when the budget got another rhythm, or other
// weeks, ends where the new one begins, see ChangePeriod and ChangeGrid. weekStart and payAnchor are those of the
// household, for a budget that does not say by which weeks it counts.
func RangeOn(b domain.Budget, day time.Time, weekStart time.Weekday, payAnchor time.Time) (start, end time.Time) {
	start, end = wholeRangeOn(b, day, Grid{WeekStart: weekStart, Payday: payAnchor})
	key := day.Format(time.DateOnly)
	for _, change := range cuts(b) {
		switch at := change.Format(time.DateOnly); {
		case at > key && change.Before(end):
			return start, change
		case at <= key && change.After(start):
			start = change
		}
	}
	return start, end
}

// RangeBefore returns the period of a budget before the one with a day.
func RangeBefore(b domain.Budget, day time.Time, weekStart time.Weekday, payAnchor time.Time) (start, end time.Time) {
	start, _ = RangeOn(b, day, weekStart, payAnchor)
	return RangeOn(b, start.Add(-time.Nanosecond), weekStart, payAnchor)
}

// EndedIn returns the periods of a budget that ended after one day and by another, such as those of a month. One that
// another rhythm or other weeks cut short counts on the day on which it would have ended: until then nobody was told what it left, and
// a month that was finished before the change stays as it was.
func EndedIn(b domain.Budget, after, until time.Time, weekStart time.Weekday, payAnchor time.Time) (out []PeriodSpan) {
	whole := func(start time.Time) time.Time {
		_, end := wholeRangeOn(b, start, Grid{WeekStart: weekStart, Payday: payAnchor})
		return end
	}
	for _, change := range cuts(b) {
		if start, end := RangeBefore(b, change, weekStart, payAnchor); !change.After(after) && whole(start).After(after) && !whole(start).After(until) {
			out = append(out, PeriodSpan{Start: start, End: end})
		}
	}
	for start, end := RangeOn(b, after, weekStart, payAnchor); !end.After(until); start, end = RangeOn(b, end, weekStart, payAnchor) {
		if !whole(start).After(until) {
			out = append(out, PeriodSpan{Start: start, End: end})
		}
	}
	return out
}

// KeyOn names the period of a budget with a day, as what is recorded for one period is.
func KeyOn(b domain.Budget, day time.Time, weekStart time.Weekday, payAnchor time.Time) string {
	start, _ := RangeOn(b, day, weekStart, payAnchor)
	return start.Format(time.DateOnly)
}

// rhythmChanges returns the days on which a budget got another rhythm, in order. The first entry of the history says
// what it was before. A day that nobody can read changes nothing, and validation refuses it.
func rhythmChanges(b domain.Budget) []time.Time {
	if len(b.PeriodHistory) == 0 {
		return nil
	}
	out := make([]time.Time, 0, len(b.PeriodHistory))
	for _, key := range slices.Sorted(maps.Keys(b.PeriodHistory))[1:] {
		if day, err := time.Parse(time.DateOnly, key); err == nil {
			out = append(out, day)
		}
	}
	return out
}

// RhythmStart returns the first day on which another rhythm that a budget gets on a day holds: that of the new period
// with the day, but not one before the month. What was in the months before stays as it was. Such a first period is
// not whole, and has its amount for the days it counts.
func RhythmStart(period domain.Period, day time.Time, weekStart time.Weekday, payAnchor time.Time) time.Time {
	start, _ := PeriodRangeAnchored(period, day, weekStart, payAnchor)
	return latest(start, dateutil.MonthStart(day))
}

func latest(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// wholeDays returns how many days the period of a budget from start to before end would have if no change of the
// rhythm or of the weeks had cut it short at either side.
func wholeDays(b domain.Budget, start, end time.Time) int {
	days := dateutil.DaysBetween(start, end)
	if !slices.ContainsFunc(cuts(b), func(change time.Time) bool {
		return dateutil.DaysBetween(change, start) == 0 || dateutil.DaysBetween(change, end) == 0
	}) {
		return days
	}
	switch p := RhythmOn(b, start); p {
	case domain.PeriodWeekly:
		return max(days, 7)
	case domain.PeriodBiweekly:
		return max(days, 14)
	default:
		return max(days, dateutil.DaysBetween(PeriodRange(p, start, time.Monday)))
	}
}

// WholePeriod reports whether the period of a budget from start to before end is one of the rhythm that it has on a day,
// and no change of the rhythm or of the weeks cut it short. Only such periods can be compared with the amount of that day.
func WholePeriod(b domain.Budget, start, end, day time.Time) bool {
	return RhythmOn(b, start) == RhythmOn(b, day) && wholeDays(b, start, end) == dateutil.DaysBetween(start, end)
}

// rhythmSince forgets what rhythm a budget had before a day, so that the one of the day also holds before it.
func rhythmSince(b domain.Budget, day time.Time) domain.Budget {
	if len(b.PeriodHistory) == 0 {
		return b
	}
	was, key, history := RhythmOn(b, day), day.Format(time.DateOnly), maps.Clone(b.PeriodHistory)
	maps.DeleteFunc(history, func(from string, _ domain.Period) bool { return from < key })
	history[key], b.PeriodHistory = was, history
	return tidyRhythm(b)
}

// rhythmUntil forgets each rhythm that a budget would get after a day, so that the one of the day stays for good.
func rhythmUntil(b domain.Budget, day time.Time) domain.Budget {
	b.Period = RhythmOn(b, day)
	key := day.Format(time.DateOnly)
	history := maps.Clone(b.PeriodHistory)
	maps.DeleteFunc(history, func(from string, _ domain.Period) bool { return from > key })
	b.PeriodHistory = history
	return tidyRhythm(b)
}

// rhythmFrom gives a budget a rhythm from a day on. What it was before is written down with the first change. The same
// rhythm as before needs no entry when a whole period of it begins on the day. Otherwise the day still parts what the
// budget had before from what it has now.
func rhythmFrom(b domain.Budget, period domain.Period, start, before time.Time, weekStart time.Weekday, payAnchor time.Time) domain.Budget {
	b = rhythmUntil(b, before)
	was := b.Period
	b.Period = period
	b = settleGrid(b, start, before, Grid{WeekStart: weekStart, Payday: payAnchor})
	if whole, _ := PeriodRangeAnchored(period, start, weekStart, payAnchor); was == period && whole.Equal(start) {
		return b
	}
	if b.PeriodHistory == nil {
		b.PeriodHistory = map[string]domain.Period{before.Format(time.DateOnly): was}
	}
	b.PeriodHistory[start.Format(time.DateOnly)] = period
	return b
}

// tidyRhythm leaves out a history without a change, and that of the weeks when no rhythm depends on them.
func tidyRhythm(b domain.Budget) domain.Budget {
	if len(b.PeriodHistory) < 2 {
		b.PeriodHistory = nil
	}
	if !needsGrid(b) {
		b.GridHistory = nil
	}
	return b
}
