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
	b.RolloverStart = start
	b.LimitHistory = map[string]int64{start.Format(time.DateOnly): b.Limit.Amount}
	return b
}

// StartEarlier moves the first day of a budget that has not begun to the period that contains day, with the
// amount of its old first day. What was recorded before that day, such as the zero that LimitFrom writes for
// the period before a change, was about a time without the budget. It would otherwise count from its day on.
// Later amounts stay, raises too. The carry-over begins with the budget, unless it was to begin later.
func StartEarlier(b domain.Budget, day time.Time, weekStart time.Weekday, payAnchor time.Time) (domain.Budget, error) {
	old := dateutil.DayStart(b.EffectiveFrom)
	start, _ := PeriodRangeAnchored(b.Period, day, weekStart, payAnchor)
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

// StartCarry makes a budget carry money over from the period that contains day.
func StartCarry(b domain.Budget, day time.Time, weekStart time.Weekday, payAnchor time.Time) (domain.Budget, error) {
	start, end := PeriodRangeAnchored(b.Period, day, weekStart, payAnchor)
	base, err := BaseInPeriod(b, start, end)
	if err != nil {
		return domain.Budget{}, err
	}
	b.RolloverStart = start
	b.LimitHistory = copyAmounts(b.LimitHistory)
	b.LimitHistory[start.Format(time.DateOnly)] = base.Amount
	return b, nil
}

// LimitFrom changes a budget's amount from AmountStart onwards: the period that contains day, or the next one
// when that is a week or two weeks that began in the month before. Earlier periods keep theirs, and changes
// recorded for later periods are replaced. Zero leaves the budget without money from then on; its standing
// amount stays the last positive one, which other code relies on. A screen uses NewAmount.
func LimitFrom(b domain.Budget, amount int64, day time.Time, weekStart time.Weekday, payAnchor time.Time) (domain.Budget, error) {
	if day.IsZero() {
		return domain.Budget{}, fmt.Errorf("budget effective date is required")
	}
	if amount < 0 {
		return domain.Budget{}, fmt.Errorf("budget %q: a limit cannot be negative", b.ID)
	}
	start := AmountStart(b.Period, day, weekStart, payAnchor)
	startKey := start.Format(time.DateOnly)
	baseline, _ := PreviousPeriodRangeAnchored(b.Period, start, weekStart, payAnchor)
	if !b.RolloverStart.IsZero() && b.RolloverStart.Before(baseline) {
		baseline = b.RolloverStart
	}
	prior, err := BudgetBaseAt(b, baseline)
	if err != nil {
		return domain.Budget{}, err
	}
	history := copyAmounts(b.LimitHistory)
	// BudgetBaseAt extends the oldest entry backwards, so write that down before adding an older one.
	if !hasKeyBefore(history, startKey) {
		history[baseline.Format(time.DateOnly)] = prior.Amount
	}
	maps.DeleteFunc(history, func(key string, _ int64) bool { return key >= startKey })
	history[startKey] = amount
	b.LimitHistory = history
	if amount > 0 {
		b.Limit = money.New(amount, b.Limit.Currency)
	}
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

// ChangePeriod moves a budget to another cadence from the period that contains day, with a new
// amount. Its amounts and carry-over start afresh, but one-off changes are kept: dropping only the
// credit of a cover would lose money. The current period's stay with it, the others go to the new
// period that contains their middle, added up where several meet. The first day of the budget becomes that
// of a new period: a period that begins before the budget does has no limit.
func ChangePeriod(b domain.Budget, period domain.Period, amount int64, day time.Time, weekStart time.Weekday, payAnchor time.Time) (domain.Budget, error) {
	start, _ := PeriodRangeAnchored(period, day, weekStart, payAnchor)
	startKey := start.Format(time.DateOnly)
	currentKey := PeriodKeyWithWeekStart(b.Period, day, payAnchor, weekStart)
	was := b.Period
	moved := func(key string) (string, error) {
		if key == currentKey {
			return startKey, nil
		}
		date, err := time.Parse(time.DateOnly, key)
		if err != nil {
			return "", fmt.Errorf("budget cadence period: %w", err)
		}
		from, end := PeriodRangeAnchored(was, date, weekStart, payAnchor)
		return PeriodKeyWithWeekStart(period, from.Add(end.Sub(from)/2), payAnchor, weekStart), nil
	}
	b.Period = period
	b.Limit = money.New(amount, b.Limit.Currency)
	b.RolloverStart = start
	if !b.EffectiveFrom.IsZero() {
		first, end := PeriodRangeAnchored(period, b.EffectiveFrom, weekStart, payAnchor)
		if first.Before(b.EffectiveFrom) && !end.After(start) {
			first = end // It began within a period that is over by now, so the next one is its first whole one.
		}
		b.EffectiveFrom = first
	}
	b.LimitHistory = map[string]int64{startKey: amount}
	var err error
	if b.PeriodBoosts, err = rekeyAmounts(b.PeriodBoosts, moved); err != nil {
		return domain.Budget{}, err
	}
	if b.PeriodTopups, err = rekeyAmounts(b.PeriodTopups, moved); err != nil {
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

// Grid is how days fall into periods: the first day of the week, and a day on which pay came in or
// zero for none.
type Grid struct {
	WeekStart time.Weekday
	Payday    time.Time
}

// ChangeGrid moves what a budget has recorded per period to the periods of another grid that contain
// the middle of the old ones. Two periods of one grid never meet in the other; when a record names no
// period of its grid and two do meet, nothing is lost: money is added up, notes are put together, and
// the later limit counts.
func ChangeGrid(b domain.Budget, was, next Grid) (domain.Budget, error) {
	moved := func(key string) (string, error) {
		date, err := time.Parse(time.DateOnly, key)
		if err != nil {
			return "", fmt.Errorf("budget %q period: %w", b.ID, err)
		}
		from, end := PeriodRangeAnchored(b.Period, date, was.WeekStart, was.Payday)
		return PeriodKeyWithWeekStart(b.Period, from.Add(end.Sub(from)/2), next.Payday, next.WeekStart), nil
	}
	out := b
	var err error
	if out.PeriodBoosts, err = rekeyAmounts(b.PeriodBoosts, moved); err != nil {
		return domain.Budget{}, err
	}
	if out.PeriodTopups, err = rekeyAmounts(b.PeriodTopups, moved); err != nil {
		return domain.Budget{}, err
	}
	if out.LimitHistory, err = rekey(b.LimitHistory, moved, func(_, later int64) int64 { return later }); err != nil {
		return domain.Budget{}, err
	}
	if out.PeriodNotes, err = rekey(b.PeriodNotes, moved, func(earlier, later string) string { return earlier + "\n" + later }); err != nil {
		return domain.Budget{}, err
	}
	for _, first := range []*time.Time{&out.RolloverStart, &out.EffectiveFrom} {
		if first.IsZero() {
			continue
		}
		key, err := moved(first.Format(time.DateOnly))
		if err != nil {
			return domain.Budget{}, err
		}
		if *first, err = time.Parse(time.DateOnly, key); err != nil {
			return domain.Budget{}, fmt.Errorf("budget %q first day: %w", b.ID, err)
		}
	}
	if b.RecurringCover != nil && b.RecurringCover.LastAppliedPeriod != "" {
		cover := *b.RecurringCover
		if cover.LastAppliedPeriod, err = moved(cover.LastAppliedPeriod); err != nil {
			return domain.Budget{}, err
		}
		out.RecurringCover = &cover
	}
	return out, nil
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
		next, err := ChangePeriod(*previous, b.Period, b.Limit.Amount, day, weekStart, payAnchor)
		if err != nil {
			return domain.Budget{}, err
		}
		return withHistoryOf(b, next, true), nil
	}
	next := *previous
	start, _ := PeriodRangeAnchored(b.Period, day, weekStart, payAnchor)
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
	next.RolloverStart = b.RolloverStart
	if b.Rollover && !previous.Rollover {
		var err error
		if next, err = StartCarry(next, day, weekStart, payAnchor); err != nil {
			return domain.Budget{}, err
		}
	}
	return withHistoryOf(b, next, false), nil
}

// withHistoryOf takes the fields the history rules own from next. The one-off changes in b are the
// caller's own unless the cadence changed.
func withHistoryOf(b, next domain.Budget, periodChanged bool) domain.Budget {
	b.Limit, b.LimitHistory, b.RolloverStart = next.Limit, copyAmounts(next.LimitHistory), next.RolloverStart
	if periodChanged {
		b.PeriodBoosts, b.PeriodTopups, b.RecurringCover = next.PeriodBoosts, next.PeriodTopups, next.RecurringCover
		b.EffectiveFrom = next.EffectiveFrom
	}
	return b
}

func copyAmounts(values map[string]int64) map[string]int64 {
	out := make(map[string]int64, len(values)+2)
	maps.Copy(out, values)
	return out
}
