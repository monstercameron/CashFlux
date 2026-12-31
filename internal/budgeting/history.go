// SPDX-License-Identifier: MIT

package budgeting

import (
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// StartBudget prepares a new budget: its amount and its carry-over begin with the period that
// contains day. The start is always recorded, because the household can switch to a method that
// carries money over later.
func StartBudget(b domain.Budget, day time.Time, weekStart time.Weekday, payAnchor time.Time) domain.Budget {
	start, _ := PeriodRangeAnchored(b.Period, day, weekStart, payAnchor)
	b.RolloverStart, b.PeriodHistory, b.CarriedUntil, b.ReleasedCarry = start, nil, nil, nil
	b.LimitHistory, b.GridHistory = map[string]int64{start.Format(time.DateOnly): b.Limit.Amount}, nil
	return WithGrid(b, Grid{WeekStart: weekStart, Payday: payAnchor})
}

// StartEarlier moves the first day of a budget that has not begun to the period that contains day, with the
// amount of its old first day. What was recorded before that day, such as the zero that LimitFrom writes for
// the period before a change, was about a time without the budget. It would otherwise count from its day on.
// Later amounts stay, raises too. The carry-over begins with the budget, unless it was to begin later.
func StartEarlier(b domain.Budget, day time.Time, weekStart time.Weekday, payAnchor time.Time) (domain.Budget, error) {
	old := dateutil.DayStart(b.EffectiveFrom)
	b = rhythmSince(b, old)
	start, _ := RangeOn(b, day, weekStart, payAnchor)
	if b.EffectiveFrom.IsZero() || !old.After(start) {
		return b, nil
	}
	base, err := BudgetBaseAt(b, old)
	if err != nil {
		return domain.Budget{}, err
	}
	if len(b.LimitHistory) > 0 {
		b.LimitHistory = copyAmounts(b.LimitHistory)
		oldKey := old.Format(time.DateOnly)
		maps.DeleteFunc(b.LimitHistory, func(key string, _ int64) bool { return key <= oldKey })
		b.LimitHistory[start.Format(time.DateOnly)] = base.Amount
	}
	if !dateutil.DayStart(b.RolloverStart).After(old) {
		b.RolloverStart = start
	}
	b.EffectiveFrom = start
	return b, nil
}

// StartCarry makes a budget carry money over from the period that contains day. One that stopped to in the same period goes on
// with what it had.
func StartCarry(b domain.Budget, day time.Time, weekStart time.Weekday, payAnchor time.Time) (domain.Budget, error) {
	start, end := RangeOn(b, day, weekStart, payAnchor)
	base, err := BaseInPeriod(b, start, end)
	if err != nil {
		return domain.Budget{}, err
	}
	b, b.RolloverStart = resumeCarry(b, start)
	b.LimitHistory = copyAmounts(b.LimitHistory)
	b.LimitHistory[start.Format(time.DateOnly)] = base.Amount
	return b, nil
}

// LimitFrom changes a budget's amount from AmountStart onwards: the period that contains day, or the next one
// when that is a week or two weeks that began in the month before. Earlier periods keep theirs, and changes
// recorded for later periods are replaced, another rhythm too. Zero leaves the budget without money from then on;
// its standing amount stays the last positive one, which other code relies on. A screen uses NewAmount.
func LimitFrom(b domain.Budget, amount int64, day time.Time, weekStart time.Weekday, payAnchor time.Time) (domain.Budget, error) {
	if day.IsZero() {
		return domain.Budget{}, fmt.Errorf("budget effective date is required")
	}
	if amount < 0 {
		return domain.Budget{}, fmt.Errorf("budget %q: a limit cannot be negative", b.ID)
	}
	was, start := b, AmountStart(b, day, weekStart, payAnchor)
	b = rhythmUntil(b, start)
	before, _ := RangeBefore(b, start, weekStart, payAnchor)
	b, err := amountFrom(b, amount, start, before)
	if err == nil && len(rhythmChanges(b)) != len(rhythmChanges(was)) {
		b, err = toOwnPeriods(b, was, start, weekStart, payAnchor)
	}
	if err == nil && amount > 0 {
		b.Limit = money.New(amount, b.Limit.Currency)
	}
	return b, err
}

// toOwnPeriods moves what is recorded for single periods after a day to those that a budget has now, by their middle.
// was is the budget with the periods it had: a rhythm that was planned for later may have gone with them.
func toOwnPeriods(b, was domain.Budget, day time.Time, weekStart time.Weekday, payAnchor time.Time) (domain.Budget, error) {
	return moveRecords(b, func(key string) (string, error) {
		date, err := time.Parse(time.DateOnly, key)
		if err != nil {
			return "", fmt.Errorf("budget %q period: %w", b.ID, err)
		}
		from, end := RangeOn(was, date, weekStart, payAnchor)
		if !from.After(day) {
			return key, nil
		}
		return KeyOn(b, from.Add(end.Sub(from)/2), weekStart, payAnchor), nil
	})
}

// amountFrom records an amount from the first day of a period on, and what the budget had in the one before.
func amountFrom(b domain.Budget, amount int64, start, before time.Time) (domain.Budget, error) {
	if !b.RolloverStart.IsZero() && b.RolloverStart.Before(before) {
		before = b.RolloverStart
	}
	prior, err := BudgetBaseAt(b, before)
	if err != nil {
		return domain.Budget{}, err
	}
	startKey, history := start.Format(time.DateOnly), copyAmounts(b.LimitHistory)
	// BudgetBaseAt extends the oldest entry backwards, so write that down before adding an older one.
	if !hasKeyBefore(history, startKey) {
		history[before.Format(time.DateOnly)] = prior.Amount
	}
	maps.DeleteFunc(history, func(key string, _ int64) bool { return key >= startKey })
	history[startKey] = amount
	b.LimitHistory = history
	return b, nil
}

func hasKeyBefore(history map[string]int64, limit string) bool {
	for key := range history {
		if key < limit {
			return true
		}
	}
	return false
}

// ChangePeriod gives a budget another rhythm and an amount for it, from RhythmStart on. What was before keeps its
// rhythm, its amounts and what it carries over. The old period that runs into the new one ends there, and has its
// amount for the days it still counts, see ActivePeriod. A budget that has nothing before its running period, or
// before this month, has nothing to keep: all of it gets the new rhythm, as if it had been added with it. When it
// gets back the rhythm that it had before a change in this month, nothing was cut, see rhythmAgain.
//
// One-off changes are never lost: those of the period that runs now go to the new one, and those of periods that no
// longer are go to the new period that contains their middle, added up where several meet.
func ChangePeriod(b domain.Budget, period domain.Period, amount int64, day, now time.Time, weekStart time.Weekday, payAnchor time.Time) (domain.Budget, error) {
	grid := gridForNew(b, day, Grid{WeekStart: weekStart, Payday: payAnchor})
	was, start := b, RhythmStart(period, day, grid.WeekStart, grid.Payday)
	running, _ := RangeOn(was, day, weekStart, payAnchor)
	began := firstBegan(b, weekStart, payAnchor)
	past := b.EffectiveFrom.IsZero() || began.Before(start) && (began.Before(running) || began.Before(dateutil.MonthStart(day)))
	again, changed, err := rhythmAgain(b, period, amount, day, now, weekStart, payAnchor)
	switch {
	case err != nil:
		return domain.Budget{}, err
	case !changed.IsZero():
		b, start, past = again, changed, true
	case past:
		before, _ := RangeOn(b, start.Add(-time.Nanosecond), weekStart, payAnchor)
		if b, err = amountFrom(b, amount, start, before); err != nil {
			return domain.Budget{}, err
		}
		b = rhythmFrom(b, period, start, before, weekStart, payAnchor)
		if dateutil.DayStart(b.RolloverStart).After(start) {
			b.RolloverStart = start
		}
	default:
		b = rhythmOfAll(b, period, amount, weekStart, payAnchor)
	}
	b.Limit = money.New(amount, b.Limit.Currency)
	next, _ := RangeOn(b, day, weekStart, payAnchor)
	moved := periodKeyMapper(was, b, running, next, start, past, weekStart, payAnchor)
	// CarriedUntil is a stop boundary, not a one-off adjustment: moving it past the start of a cut
	// period would retroactively turn carrying back on for the days before start.
	carried := b.CarriedUntil
	b.CarriedUntil = nil
	b, err = moveRecords(b, moved)
	if err != nil {
		return domain.Budget{}, err
	}
	b.CarriedUntil, err = rekey(carried, func(key string) (string, error) {
		date, err := time.Parse(time.DateOnly, key)
		if err != nil {
			return "", fmt.Errorf("budget cadence period: %w", err)
		}
		if past && date.Before(start) {
			return key, nil
		}
		return moved(key)
	}, joinCarriedOver)
	return b, err
}

// rhythmAgain gives a budget back the rhythm that it had before a change in the month of a day, as if there had been
// none, with an amount from the day on. changed is the day of that change, or zero when there is no such one, or when
// the amount would also hold for a finished month, or not yet for the week that runs now and has another one.
func rhythmAgain(b domain.Budget, period domain.Period, amount int64, day, now time.Time, weekStart time.Weekday, payAnchor time.Time) (again domain.Budget, changed time.Time, err error) {
	month, changes := dateutil.MonthStart(day), rhythmChanges(b)
	i := slices.IndexFunc(changes, func(at time.Time) bool {
		return !at.Before(month) && !at.After(day) && ActiveOn(b, at.AddDate(0, 0, -1)) && RhythmOn(b, at.AddDate(0, 0, -1)) == period
	})
	if i < 0 {
		return b, time.Time{}, nil
	}
	changed = changes[i]
	running, _ := RangeOn(b, day, weekStart, payAnchor)
	added := b.PeriodBoost(running) // It goes back to the period with the day.
	b = rhythmUntil(b, changed.AddDate(0, 0, -1))
	b.LimitHistory = copyAmounts(b.LimitHistory)
	maps.DeleteFunc(b.LimitHistory, func(from string, _ int64) bool { return from >= changed.Format(time.DateOnly) })
	if !dateutil.DayStart(b.RolloverStart).Before(changed) { // It moved to the change, from the first period after it.
		if first, end := RangeOn(b, changed, weekStart, payAnchor); first.Before(changed) {
			b.RolloverStart = end
		}
	}
	had, err := StandingAmount(b, day, weekStart, payAnchor)
	if err != nil || had.Amount == amount {
		return b, changed, err
	}
	from := AmountStart(b, day, weekStart, payAnchor)
	runs := from.After(day) && AmountCounts(b, day, now, weekStart, payAnchor).Equal(day)
	if from.Before(month) || runs && had.Amount+added != amount {
		return b, time.Time{}, nil
	}
	b, err = LimitFrom(b, amount, day, weekStart, payAnchor)
	return b, changed, err
}

// rhythmOfAll gives a budget a rhythm and an amount for all of its days, as if it had been added with them. The day on
// which it began before stays as a note of the same amount, so that the rhythm it had then can begin there again.
func rhythmOfAll(b domain.Budget, period domain.Period, amount int64, weekStart time.Weekday, payAnchor time.Time) domain.Budget {
	was, began := b, firstBegan(b, weekStart, payAnchor)
	b.GridHistory = nil // It counts by the weeks of today, as every new budget does.
	start, _ := PeriodRangeAnchored(period, began, weekStart, payAnchor)
	if period == domain.PeriodWeekly || period == domain.PeriodBiweekly {
		start = latest(start, dateutil.MonthStart(began)) // The month before had no such budget.
	}
	b.EffectiveFrom, b.LimitHistory = start, map[string]int64{start.Format(time.DateOnly): amount}
	if began.After(start) {
		b.LimitHistory[began.Format(time.DateOnly)] = amount
	}
	b.RolloverStart, b.CarriedUntil = start, nil
	before, _ := RangeOn(was, start.Add(-time.Nanosecond), weekStart, payAnchor)
	if b = rhythmFrom(b, period, start, before, weekStart, payAnchor); PeriodKeyWithWeekStart(period, start, payAnchor, weekStart) == start.Format(time.DateOnly) {
		b.PeriodHistory = nil // It begins with a whole period.
	}
	return b
}

// firstBegan returns the day on which a budget began before it got its rhythm in its first month, see rhythmOfAll, or
// the one on which it begins. Every other amount is recorded for the first day of a period.
func firstBegan(b domain.Budget, weekStart time.Weekday, payAnchor time.Time) time.Time {
	began := dateutil.DayStart(b.EffectiveFrom)
	for key := range b.LimitHistory {
		day, err := time.Parse(time.DateOnly, key)
		if err == nil && day.After(began) && KeyOn(b, day, weekStart, payAnchor) != key {
			return day
		}
	}
	return began
}

// MapPeriodKeys maps each period-start key from before to its corresponding key
// in after when ChangePeriod runs on day, using the exact same mapping rules as
// moveRecords.
func MapPeriodKeys(before, after domain.Budget, keys []string, day time.Time, weekStart time.Weekday, payAnchor time.Time) (map[string]string, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	running, next, start, past := periodChangeBounds(before, after, day, weekStart, payAnchor)
	moved := periodKeyMapper(before, after, running, next, start, past, weekStart, payAnchor)
	out := make(map[string]string, len(keys))
	for _, key := range keys {
		mapped, err := moved(key)
		if err != nil {
			return nil, err
		}
		out[key] = mapped
	}
	return out, nil
}

func periodChangeBounds(before, after domain.Budget, day time.Time, weekStart time.Weekday, payAnchor time.Time) (running, next, start time.Time, past bool) {
	grid := gridForNew(before, day, Grid{WeekStart: weekStart, Payday: payAnchor})
	running, _ = RangeOn(before, day, weekStart, payAnchor)
	next, _ = RangeOn(after, day, weekStart, payAnchor)
	start = RhythmStart(after.Period, day, grid.WeekStart, grid.Payday)
	month := dateutil.MonthStart(day)
	began := firstBegan(before, weekStart, payAnchor)
	past = before.EffectiveFrom.IsZero() || began.Before(start) && (began.Before(running) || began.Before(month))
	startKey := start.Format(time.DateOnly)
	if before.PeriodHistory[startKey] == after.PeriodHistory[startKey] {
		afterChanges := rhythmChanges(after)
		for _, at := range rhythmChanges(before) {
			if !at.Before(month) && !at.After(day) &&
				ActiveOn(before, at.AddDate(0, 0, -1)) &&
				RhythmOn(before, at.AddDate(0, 0, -1)) == after.Period &&
				!slices.ContainsFunc(afterChanges, func(t time.Time) bool { return t.Equal(at) }) {
				return running, next, at, true
			}
		}
	}
	return running, next, start, past
}

func periodKeyMapper(was, after domain.Budget, running, next, start time.Time, past bool, weekStart time.Weekday, payAnchor time.Time) func(string) (string, error) {
	runningKey := running.Format(time.DateOnly)
	nextKey := next.Format(time.DateOnly)
	return func(key string) (string, error) {
		date, err := time.Parse(time.DateOnly, key)
		if err != nil {
			return "", fmt.Errorf("budget cadence period: %w", err)
		}
		from, end := RangeOn(was, date, weekStart, payAnchor)
		switch {
		case key == runningKey:
			return nextKey, nil
		case past && date.Before(start):
			return key, nil
		}
		return KeyOn(after, from.Add(end.Sub(from)/2), weekStart, payAnchor), nil
	}
}

// moveRecords moves what is recorded for single periods of a budget to other periods. Nothing is lost when two
// meet: money is added up, and notes are put together.
func moveRecords(b domain.Budget, moved func(string) (string, error)) (domain.Budget, error) {
	var err error
	if b.PeriodBoosts, err = rekeyAmounts(b.PeriodBoosts, moved); err != nil {
		return domain.Budget{}, err
	}
	if b.PeriodTopups, err = rekeyAmounts(b.PeriodTopups, moved); err != nil {
		return domain.Budget{}, err
	}
	if b.PeriodPoolCovers, err = rekeyAmounts(b.PeriodPoolCovers, moved); err != nil {
		return domain.Budget{}, err
	}
	if b.PeriodCovers, err = rekeyCovers(b.PeriodCovers, moved); err != nil {
		return domain.Budget{}, err
	}
	if b.PeriodNotes, err = rekey(b.PeriodNotes, moved, func(earlier, later string) string { return earlier + "\n" + later }); err != nil {
		return domain.Budget{}, err
	}
	if b.CarriedUntil, err = rekey(b.CarriedUntil, moved, joinCarriedOver); err != nil {
		return domain.Budget{}, err
	}
	if b.RecurringCover != nil && b.RecurringCover.LastAppliedPeriod != "" {
		cover := *b.RecurringCover
		if cover.LastAppliedPeriod, err = moved(cover.LastAppliedPeriod); err != nil {
			return domain.Budget{}, err
		}
		b.RecurringCover = &cover
	}
	return b, nil
}

// rekey moves values recorded per period. Join gets two that meet, the earlier one first.
func rekey[V any](values map[string]V, keyOf func(string) (string, error), join func(earlier, later V) V) (map[string]V, error) {
	if values == nil {
		return nil, nil
	}
	out := make(map[string]V, len(values))
	for _, key := range slices.Sorted(maps.Keys(values)) {
		next, err := keyOf(key)
		if err != nil {
			return nil, err
		}
		value := values[key]
		if earlier, met := out[next]; met {
			value = join(earlier, value)
		}
		out[next] = value
	}
	return out, nil
}

// rekeyAmounts moves amounts recorded per period to other periods. Amounts that meet are added up.
func rekeyAmounts(values map[string]int64, keyOf func(string) (string, error)) (map[string]int64, error) {
	if values == nil {
		return nil, nil
	}
	out := make(map[string]int64, len(values))
	for _, key := range slices.Sorted(maps.Keys(values)) {
		next, err := keyOf(key)
		if err != nil {
			return nil, err
		}
		if out[next], err = money.Add(out[next], values[key]); err != nil {
			return nil, fmt.Errorf("re-key budget amount: %w", err)
		}
	}
	return out, nil
}

// PrepareBudgetWrite applies the rules above to a budget that is stored as a whole, comparing it
// with the stored one. The history in b is ignored, except an explicit zero for the period that
// contains day. The currency of a stored budget cannot change.
func PrepareBudgetWrite(b domain.Budget, previous *domain.Budget, day time.Time, weekStart time.Weekday, payAnchor time.Time) (domain.Budget, error) {
	if day.IsZero() {
		return domain.Budget{}, fmt.Errorf("budget effective date is required")
	}
	if previous == nil {
		return StartBudget(b, day, weekStart, payAnchor), nil
	}
	if previous.Limit.Currency != b.Limit.Currency {
		return domain.Budget{}, fmt.Errorf("budget %q: changing currency would reinterpret limit history", b.ID)
	}
	latest := ""
	for key := range previous.LimitHistory {
		if _, err := time.Parse(time.DateOnly, key); err != nil {
			return domain.Budget{}, fmt.Errorf("budget %q limit history: %w", b.ID, err)
		}
		latest = max(latest, key)
	}
	if previous.Period != b.Period {
		next, err := ChangePeriod(*previous, b.Period, b.Limit.Amount, day, day, weekStart, payAnchor)
		if err != nil {
			return domain.Budget{}, err
		}
		return withHistoryOf(b, next, true), nil
	}
	next := *previous
	start, _ := RangeOn(next, day, weekStart, payAnchor)
	zero, given := b.LimitHistory[start.Format(time.DateOnly)]
	explicitZero := given && zero == 0
	// Older clients let the standing amount drift from the last recorded one.
	drifted := latest != "" && previous.LimitHistory[latest] > 0 && previous.LimitHistory[latest] != b.Limit.Amount
	if explicitZero || previous.Limit != b.Limit || drifted {
		amount := b.Limit.Amount
		if explicitZero {
			amount = 0
		}
		var err error
		if next, err = LimitFrom(next, amount, day, weekStart, payAnchor); err != nil {
			return domain.Budget{}, err
		}
	}
	next.RolloverStart, next.RolloverCapPeriods = b.RolloverStart, b.RolloverCapPeriods
	if b.Rollover && !previous.Rollover {
		var err error
		if next, err = StartCarry(next, day, weekStart, payAnchor); err != nil {
			return domain.Budget{}, err
		}
	} else if previous.Rollover && !b.Rollover {
		next = StopCarry(next, *previous, day, weekStart, payAnchor)
	} else if b.Rollover && previous.RolloverCapPeriods != b.RolloverCapPeriods {
		next = CapCarry(next, *previous, day, weekStart, payAnchor)
	}
	return withHistoryOf(b, next, false), nil
}

// withHistoryOf takes the fields the history rules own from next. The one-off changes in b are the
// caller's own unless the cadence changed.
func withHistoryOf(b, next domain.Budget, periodChanged bool) domain.Budget {
	b.Limit, b.LimitHistory, b.RolloverStart = next.Limit, copyAmounts(next.LimitHistory), next.RolloverStart
	b.Period, b.PeriodHistory, b.GridHistory, b.CarriedUntil, b.ReleasedCarry = next.Period, next.PeriodHistory, next.GridHistory, next.CarriedUntil, next.ReleasedCarry
	if periodChanged {
		b.PeriodBoosts, b.PeriodTopups, b.PeriodPoolCovers, b.PeriodCovers, b.PeriodNotes, b.RecurringCover = next.PeriodBoosts, next.PeriodTopups, next.PeriodPoolCovers, next.PeriodCovers, next.PeriodNotes, next.RecurringCover
		b.EffectiveFrom = next.EffectiveFrom
	}
	return b
}

func rekeyCovers(values map[string]map[string]int64, keyOf func(string) (string, error)) (map[string]map[string]int64, error) {
	if len(values) == 0 {
		return nil, nil
	}
	out := make(map[string]map[string]int64, len(values))
	for _, k := range slices.Sorted(maps.Keys(values)) {
		to, err := keyOf(k)
		if err != nil {
			return nil, err
		}
		if out[to] == nil {
			out[to] = make(map[string]int64, len(values[k]))
		}
		for id, amt := range values[k] {
			sum, err := money.Add(out[to][id], amt)
			if err != nil {
				return nil, err
			}
			if sum == 0 {
				delete(out[to], id)
			} else {
				out[to][id] = sum
			}
		}
		if len(out[to]) == 0 {
			delete(out, to)
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

func joinCarriedOver(earlier, later domain.CarriedOver) domain.CarriedOver {
	eff := later.EffectiveMonth
	if !earlier.EffectiveMonth.IsZero() && (eff.IsZero() || earlier.EffectiveMonth.Before(eff)) {
		eff = earlier.EffectiveMonth
	}
	return domain.CarriedOver{Since: earlier.Since, CapPeriods: later.CapPeriods, EffectiveMonth: eff}
}

func copyAmounts(values map[string]int64) map[string]int64 {
	out := make(map[string]int64, len(values)+2)
	maps.Copy(out, values)
	return out
}
