// SPDX-License-Identifier: MIT

package budgeting

import (
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// Grid is how days fall into weeks and into two weeks: the first day of the week, and a day on which pay came in or
// zero for none.
type Grid = domain.BudgetGrid

// gridOn returns the grid by which the periods of a budget fall on a day. A budget that has none written down has that
// of the household.
func gridOn(b domain.Budget, day time.Time, household Grid) Grid {
	key, latest, earliest := day.Format(time.DateOnly), "", ""
	for from := range b.GridHistory {
		if earliest == "" || from < earliest {
			earliest = from
		}
		if from <= key && from > latest {
			latest = from
		}
	}
	switch {
	case latest != "":
		return b.GridHistory[latest]
	case earliest != "":
		return b.GridHistory[earliest]
	}
	return household
}

// lastGrid returns the grid that a budget has for good, and the day from which it holds, or "" when none is written down.
func lastGrid(b domain.Budget, household Grid) (Grid, string) {
	last := ""
	for from := range b.GridHistory {
		last = max(last, from)
	}
	if last == "" {
		return household, ""
	}
	return b.GridHistory[last], last
}

// byWeeks reports whether the periods of a rhythm depend on the grid. All others follow the calendar.
func byWeeks(p domain.Period) bool { return p == domain.PeriodWeekly || p == domain.PeriodBiweekly }

// sameWeeks reports whether two grids give a rhythm the same periods. Another payday two weeks later changes nothing.
func sameWeeks(p domain.Period, one, other Grid) bool {
	if !byWeeks(p) {
		return true
	}
	first, _ := PeriodRangeAnchored(p, epochMonday, one.WeekStart, one.Payday)
	second, _ := PeriodRangeAnchored(p, epochMonday, other.WeekStart, other.Payday)
	return first.Equal(second)
}

// sameGrid reports whether two grids give a budget the same periods, in every rhythm it had, has or will have.
func sameGrid(b domain.Budget, one, other Grid) bool {
	for _, p := range b.PeriodHistory {
		if !sameWeeks(p, one, other) {
			return false
		}
	}
	return sameWeeks(b.Period, one, other)
}

// needsGrid reports whether a budget has, had or will have periods that depend on a grid.
func needsGrid(b domain.Budget) bool {
	return byWeeks(b.Period) || slices.ContainsFunc(slices.Collect(maps.Values(b.PeriodHistory)), byWeeks)
}

// OtherGrid reports whether a budget still counts by other weeks than the household does now, such as one that comes
// back from before a change of them, or from another household.
func OtherGrid(b domain.Budget, household Grid) bool {
	own, _ := lastGrid(b, household)
	return !sameGrid(b, own, household)
}

// WithGrid writes down by which grid a budget has counted all its days, when it has not said so itself.
func WithGrid(b domain.Budget, grid Grid) domain.Budget {
	if len(b.GridHistory) > 0 || !needsGrid(b) {
		return b
	}
	first := ""
	for key := range b.LimitHistory {
		if first == "" || key < first {
			first = key
		}
	}
	if !b.EffectiveFrom.IsZero() {
		first = b.EffectiveFrom.Format(time.DateOnly)
	}
	if first == "" {
		first = epochMonday.Format(time.DateOnly)
	}
	b.GridHistory = map[string]Grid{first: grid}
	return b
}

// gridFrom lets a budget count by a grid from a day on, which is the first of a period. before is a day of the period
// before it: from that on the budget says what it had until now. Grids that say the same are put together.
func gridFrom(b domain.Budget, start, before time.Time, was, next Grid) domain.Budget {
	key, history := start.Format(time.DateOnly), make(map[string]Grid, len(b.GridHistory)+2)
	maps.Copy(history, b.GridHistory)
	maps.DeleteFunc(history, func(from string, _ Grid) bool { return from >= key })
	if len(history) == 0 {
		history[before.Format(time.DateOnly)] = was
	}
	history[key] = next
	keys := slices.Sorted(maps.Keys(history))
	kept := keys[0]
	for _, from := range keys[1:] {
		if sameGrid(b, history[kept], history[from]) {
			history[kept] = history[from]
			delete(history, from)
			continue
		}
		kept = from
	}
	b.GridHistory = history
	return b
}

// gridForNew returns the grid for a rhythm that a budget gets on a day: that of the household, or the one of then for a
// day before the last change of it.
func gridForNew(b domain.Budget, day time.Time, household Grid) Grid {
	if _, last := lastGrid(b, household); day.Format(time.DateOnly) >= last {
		return household
	}
	return gridOn(b, day, household)
}

// settleGrid lets a budget with a new rhythm from a day on count by the weeks of the household, also when what it had
// before did not depend on them.
func settleGrid(b domain.Budget, start, before time.Time, household Grid) domain.Budget {
	own, last := lastGrid(b, household)
	switch {
	case !byWeeks(b.Period) || own == household && last != "":
		return b
	case last == "":
		return WithGrid(b, household)
	}
	return gridFrom(b, latest(start, dayOf(last)), before, own, household)
}

// withLastGrid notes a payday or a first day of the week that gives a budget the same periods as the last one, for the
// rhythm that it may get next.
func withLastGrid(b domain.Budget, last string, grid Grid) domain.Budget {
	switch len(b.GridHistory) {
	case 0:
		return b
	case 1:
		b.GridHistory = nil
		return WithGrid(b, grid)
	}
	b.GridHistory = maps.Clone(b.GridHistory)
	b.GridHistory[last] = grid
	return b
}

// gridChanges returns the days on which a budget began to count by other weeks and got other periods by that, in order.
// A day that nobody can read changes nothing, and validation refuses it.
func gridChanges(b domain.Budget) []time.Time {
	if len(b.GridHistory) < 2 {
		return nil
	}
	var out []time.Time
	keys := slices.Sorted(maps.Keys(b.GridHistory))
	for i, key := range keys[1:] {
		day, err := time.Parse(time.DateOnly, key)
		if err == nil && !sameWeeks(RhythmOn(b, day), b.GridHistory[keys[i]], b.GridHistory[key]) {
			out = append(out, day)
		}
	}
	return out
}

// cuts returns the days on which a budget got another rhythm or another grid, in order. A period ends before each.
func cuts(b domain.Budget) []time.Time {
	rhythms, grids := rhythmChanges(b), gridChanges(b)
	if len(grids) == 0 {
		return rhythms
	}
	all := append(rhythms, grids...)
	slices.SortFunc(all, time.Time.Compare)
	return slices.CompactFunc(all, time.Time.Equal)
}

// wholeRangeOn returns the period with a day as it would be if nothing had cut it short.
func wholeRangeOn(b domain.Budget, day time.Time, household Grid) (start, end time.Time) {
	grid := gridOn(b, day, household)
	return PeriodRangeAnchored(RhythmOn(b, day), day, grid.WeekStart, grid.Payday)
}

// beforeLastGrid returns a budget as it would be without the last change of its weeks.
func beforeLastGrid(b domain.Budget, last string) domain.Budget {
	b.GridHistory = maps.Clone(b.GridHistory)
	delete(b.GridHistory, last)
	return b
}

// partedAt lets a period of a budget begin on a day also when the weeks from then on are those of before.
func partedAt(b domain.Budget, start time.Time, household Grid) domain.Budget {
	before, _ := RangeBefore(b, start, household.WeekStart, household.Payday)
	history := map[string]domain.Period{before.Format(time.DateOnly): RhythmOn(b, before)}
	maps.Copy(history, b.PeriodHistory)
	history[start.Format(time.DateOnly)] = RhythmOn(b, start)
	b.PeriodHistory = history
	return b
}

// RunsSince returns the first day of the period of a budget with a day. When that began with other weeks, it is the
// first day of the one that ran then: what was done in that one counts for this one.
func RunsSince(b domain.Budget, day time.Time, weekStart time.Weekday, payAnchor time.Time) time.Time {
	start, _ := RangeOn(b, day, weekStart, payAnchor)
	if _, last := lastGrid(b, Grid{}); len(b.GridHistory) > 1 && start.Format(time.DateOnly) == last {
		start, _ = RangeOn(beforeLastGrid(b, last), start, weekStart, payAnchor)
	}
	return start
}

// ChangeGrid lets a budget count by other weeks from a day on, which is today: another first day of the week, or
// another payday. was is the grid of the household until now, for a budget that has none written down.
//
// It is like another rhythm, see ChangePeriod. The new weeks hold from the first day of the new period with the day, but
// not from before the period that runs or before the month. So no period that is over changes: not its days, its
// amounts, its rhythm or what it left. What is cut short has its amount for the days that it counts. A budget
// in its first period has none before it, so that one can begin earlier in the month and is whole. One that
// begins later has the new weeks from its first day.
//
// Changes in the same period count as one, so that going back leaves everything as it was. There are three exceptions:
// what was recorded for two later weeks that met in one, see gridMove; a change that cut a period in the month
// before, which is over and stays as it is; and a new amount since then, which holds from the day of the cut on and not
// for what was before.
func ChangeGrid(b domain.Budget, was, next Grid, day time.Time) (domain.Budget, error) {
	return changeGrid(b, was, next, day, nil)
}

// MapGridKeys maps each period-start key from b to its corresponding key when
// ChangeGrid moves b from grid from to grid to on today, using the exact same
// mapping closure(s) passed to moveRecords inside ChangeGrid.
func MapGridKeys(b domain.Budget, from, to Grid, today time.Time, keys []string) (map[string]string, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	out := make(map[string]string, len(keys))
	for _, key := range keys {
		out[key] = key
	}
	if !needsGrid(b) {
		return out, nil
	}
	_, err := changeGrid(b, from, to, today, func(moved func(string) (string, error)) error {
		for orig, cur := range out {
			next, err := moved(cur)
			if err != nil {
				return err
			}
			out[orig] = next
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func changeGrid(b domain.Budget, was, next Grid, day time.Time, onMove func(func(string) (string, error)) error) (domain.Budget, error) {
	if !needsGrid(b) {
		return b, nil
	}
	day = dateutil.DayStart(day)
	begun, month := ActiveOn(b, day), dateutil.MonthStart(day)
	for {
		own, last := lastGrid(b, was)
		if sameGrid(b, own, next) {
			return withLastGrid(b, last, next), nil
		}
		running, _ := RangeOn(b, day, was.WeekStart, was.Payday)
		if !begun || len(b.GridHistory) < 2 || running.Format(time.DateOnly) != last || running.Before(month) {
			break // It did not begin with other weeks, or in a month that is over and says so.
		}
		before := beforeLastGrid(b, last)
		then, _ := RangeOn(before, running, was.WeekStart, was.Payday)
		earlier := dateutil.DayStart(b.EffectiveFrom).Equal(running) && then.Before(running) // It began earlier by that change.
		if start, _ := RangeOn(before, day, was.WeekStart, was.Payday); start.After(running) && !earlier {
			break // The period in which that change was made is over.
		}
		if _, amount := b.LimitHistory[last]; amount && then.Before(running) && !earlier {
			b = partedAt(b, running, was) // A new amount holds from that day on, and what was before has the old one.
			break
		}
		var moved func(string) (string, error)
		var err error
		if b, moved, err = (gridMove{was: b, next: before, household: was, day: day, begun: true, starts: true}).records(); err != nil {
			return domain.Budget{}, err
		}
		if onMove != nil {
			if err := onMove(moved); err != nil {
				return domain.Budget{}, err
			}
		}
	}
	own, _ := lastGrid(b, was)
	if !begun {
		b.GridHistory = nil
		after, moved, err := gridMove{was: b, next: WithGrid(b, next), household: own, day: day}.records()
		if err != nil {
			return domain.Budget{}, err
		}
		if onMove != nil {
			if err := onMove(moved); err != nil {
				return domain.Budget{}, err
			}
		}
		after.GridHistory = nil
		return WithGrid(after, next), nil
	}
	running, _ := RangeOn(b, day, was.WeekStart, was.Payday)
	start, _ := PeriodRangeAnchored(RhythmOn(b, day), day, next.WeekStart, next.Payday)
	first := start.Before(running) && !start.Before(month) && dateutil.DayStart(b.EffectiveFrom).Equal(running) && !slices.ContainsFunc(rhythmChanges(b), running.Equal)
	if !first {
		start = latest(latest(start, running), month)
	}
	before, _ := RangeOn(b, start.Add(-time.Nanosecond), was.WeekStart, was.Payday)
	after, moved, err := gridMove{was: b, next: gridFrom(b, start, before, own, next), household: was, day: day, begun: true, starts: first}.records()
	if err != nil {
		return domain.Budget{}, err
	}
	if onMove != nil {
		if err := onMove(moved); err != nil {
			return domain.Budget{}, err
		}
	}
	return after, nil
}

// gridMove moves what a budget has recorded to the periods of another grid. next is the budget was with the new
// history of its grids, and household the grid of one that has none written down.
//
// What holds from a day on, such as an amount, stays on its day when that is over or runs. Nothing before the
// change moves. What is planned for later moves to the period with the middle of the old one, and never to before its
// month. What is recorded for a single period, such as what was added to it, goes from the one that runs to the
// one that runs then, and else to the one with the middle of its own. When two meet, nothing is lost: money
// is added up and notes are put together.
//
// starts says that the period that runs begins on another day itself, and is not cut: then its amount goes with it.
type gridMove struct {
	was, next     domain.Budget
	household     Grid
	day           time.Time
	begun, starts bool
}

func (m gridMove) rangeOn(b domain.Budget, day time.Time) (start, end time.Time) {
	return RangeOn(b, day, m.household.WeekStart, m.household.Payday)
}

func (m gridMove) keyMapper(begins map[time.Time]time.Time) func(string) (string, error) {
	return func(key string) (string, error) {
		date, err := time.Parse(time.DateOnly, key)
		if err != nil {
			return "", fmt.Errorf("budget %q period: %w", m.was.ID, err)
		}
		return m.single(date, begins).Format(time.DateOnly), nil
	}
}

func (m gridMove) records() (domain.Budget, func(string) (string, error), error) {
	out := m.next
	var err error
	begins := map[time.Time]time.Time{} // Where later rhythms and the budget itself began, and where they begin now.
	if out.PeriodHistory, err = m.rhythms(begins); err != nil {
		return domain.Budget{}, nil, err
	}
	m.next = out
	holds := func(key string) (string, error) {
		date, err := time.Parse(time.DateOnly, key)
		if err != nil {
			return "", fmt.Errorf("budget %q amount: %w", m.was.ID, err)
		}
		if at, ok := begins[date]; ok {
			return at.Format(time.DateOnly), nil
		}
		return m.holdsFrom(date).Format(time.DateOnly), nil
	}
	if out.LimitHistory, err = rekey(m.was.LimitHistory, holds, func(_, later int64) int64 { return later }); err != nil {
		return domain.Budget{}, nil, err
	}
	for _, first := range []*time.Time{&out.RolloverStart, &out.EffectiveFrom} {
		if first.IsZero() {
			continue
		}
		at, ok := begins[dateutil.DayStart(*first)]
		if !ok {
			at = m.holdsFrom(dateutil.DayStart(*first))
		}
		*first = at
	}
	if !m.begun {
		begins[dateutil.DayStart(m.was.EffectiveFrom)] = out.EffectiveFrom
	}
	moved := m.keyMapper(begins)
	out, err = moveRecords(out, moved)
	if err != nil {
		return domain.Budget{}, nil, err
	}
	return out, moved, nil
}

// rhythms moves the days of the rhythms that a budget will get later, and notes them in begins. They stay in order.
func (m gridMove) rhythms(begins map[time.Time]time.Time) (map[string]domain.Period, error) {
	if len(m.was.PeriodHistory) == 0 {
		return m.was.PeriodHistory, nil
	}
	out, last := make(map[string]domain.Period, len(m.was.PeriodHistory)), m.day
	keys := slices.Sorted(maps.Keys(m.was.PeriodHistory))
	for _, key := range keys[1:] {
		date, err := time.Parse(time.DateOnly, key)
		if err != nil {
			return nil, fmt.Errorf("budget %q rhythm: %w", m.was.ID, err)
		}
		if date.After(m.day) {
			at := latest(m.laterStart(date, true), last.AddDate(0, 0, 1))
			begins[date], last, date = at, at, at
		}
		out[date.Format(time.DateOnly)] = m.was.PeriodHistory[key]
	}
	first := keys[0] // It says what was before the second, so it stays before that.
	if len(out) > 0 {
		first = min(first, dayOf(slices.Min(slices.Collect(maps.Keys(out)))).AddDate(0, 0, -1).Format(time.DateOnly))
	}
	out[first] = m.was.PeriodHistory[keys[0]]
	return out, nil
}

func dayOf(key string) time.Time {
	day, _ := time.Parse(time.DateOnly, key)
	return day
}

// holdsFrom returns from which day something holds that held from a day on.
func (m gridMove) holdsFrom(date time.Time) time.Time {
	start, _ := m.rangeOn(m.was, date)
	switch {
	case !start.Equal(date) && !start.After(m.day):
		return date // It names no period, and is a note of when the budget began.
	case date.After(m.day):
		return m.laterStart(date, false)
	}
	if running, _ := m.rangeOn(m.was, m.day); m.starts && running.Equal(date) {
		date, _ = m.rangeOn(m.next, m.day)
	}
	return date
}

// laterStart returns the first day of the period of the new grid that has the middle of the old one with a day to come,
// or of the next one when it begins before the month of the day. A rhythm may begin within a period: then it begins
// with the month.
func (m gridMove) laterStart(date time.Time, rhythm bool) time.Time {
	from, end := m.rangeOn(m.was, date)
	if rhythm {
		from, end = wholeRangeOn(m.was, date, m.household)
	}
	grid, _ := lastGrid(m.next, m.household)
	start, after := PeriodRangeAnchored(RhythmOn(m.was, date), from.Add(end.Sub(from)/2), grid.WeekStart, grid.Payday)
	month := dateutil.MonthStart(date)
	switch {
	case rhythm:
		if start = latest(start, month); !start.After(m.day) {
			return after
		}
	case start.Before(month) && from.Equal(date):
		return after
	}
	return start
}

// single returns the first day of the period to which something goes that is recorded for the one with a day.
func (m gridMove) single(date time.Time, begins map[time.Time]time.Time) time.Time {
	from, end := m.rangeOn(m.was, date)
	if m.begun && end.After(m.day) && !from.After(m.day) {
		at, _ := m.rangeOn(m.next, m.day)
		return at
	}
	if !from.After(m.day) {
		return date
	}
	at, _ := m.rangeOn(m.next, from.Add(end.Sub(from)/2))
	for was, now := range begins {
		if !was.After(from) {
			at = latest(at, now)
		}
	}
	return at
}
