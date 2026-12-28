// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// pressModifiers holds the modifier keys held when a calendar day was pressed.
type pressModifiers struct {
	ctrl  bool // Ctrl, or Command (Meta) on a Mac
	shift bool
}

// daySelection tracks the Shift anchor and modifier state for one mounted calendar view.
type daySelection struct {
	mu     sync.Mutex
	anchor time.Time
	mods   pressModifiers
}

func (s *daySelection) setModifiers(m pressModifiers) {
	s.mu.Lock()
	s.mods = m
	s.mu.Unlock()
}

func (s *daySelection) takeModifiers() pressModifiers {
	s.mu.Lock()
	m := s.mods
	s.mods = pressModifiers{}
	s.mu.Unlock()
	return m
}

func (s *daySelection) getAnchor() time.Time {
	s.mu.Lock()
	a := s.anchor
	s.mu.Unlock()
	return a
}

func (s *daySelection) setAnchor(day time.Time) {
	s.mu.Lock()
	s.anchor = dateOnly(day)
	s.mu.Unlock()
}

func (s *daySelection) clear() {
	s.mu.Lock()
	s.anchor = time.Time{}
	s.mods = pressModifiers{}
	s.mu.Unlock()
}

func dateOnly(day time.Time) time.Time {
	if day.IsZero() {
		return time.Time{}
	}
	y, m, d := day.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// sortedDays deduplicates, sorts ascending, and caps days at transactions.MaxCalendarDays.
func normalDays(days []time.Time) []time.Time {
	seen := make(map[time.Time]bool, min(len(days), transactions.MaxCalendarDays))
	out := make([]time.Time, 0, min(len(days), transactions.MaxCalendarDays))
	for _, raw := range days {
		d := dateOnly(raw)
		if d.IsZero() || seen[d] {
			continue
		}
		seen[d] = true
		out = append(out, d)
		if len(out) == transactions.MaxCalendarDays {
			break
		}
	}
	slices.SortFunc(out, func(a, b time.Time) int { return a.Compare(b) })
	return out
}

// parseDays reads YYYY-MM-DD dates from repeated or comma-separated query parameters.
// Non-dates are ignored, duplicates are dropped, and at most MaxCalendarDays are kept.
func parseDays(values []string) []time.Time {
	var raw []time.Time
	for _, value := range values {
		for part := range strings.SplitSeq(value, ",") {
			d, err := time.Parse(time.DateOnly, strings.TrimSpace(part))
			if err != nil {
				continue
			}
			raw = append(raw, d)
		}
	}
	return normalDays(raw)
}

// formatDays writes days as a comma-separated YYYY-MM-DD query value.
func formatDays(days []time.Time) string {
	days = normalDays(days)
	if len(days) == 0 {
		return ""
	}
	parts := make([]string, len(days))
	for i, d := range days {
		parts[i] = d.Format(time.DateOnly)
	}
	return strings.Join(parts, ",")
}

// daySet builds a lookup set of YYYY-MM-DD strings for chosen days.
func daySet(days []time.Time) map[string]bool {
	out := make(map[string]bool, len(days))
	for _, d := range days {
		out[d.Format(time.DateOnly)] = true
	}
	return out
}

// pressDays returns the chosen days and next anchor after pressing a calendar day.
func pressDays(current []time.Time, anchor, pressed time.Time, mod pressModifiers) ([]time.Time, time.Time) {
	now := normalDays(current)
	pressed = dateOnly(pressed)
	anchor = dateOnly(anchor)
	if pressed.IsZero() {
		return now, anchor
	}
	if !mod.shift {
		if !mod.ctrl {
			return []time.Time{pressed}, pressed
		}
		if i := slices.IndexFunc(now, func(d time.Time) bool { return d.Equal(pressed) }); i >= 0 {
			return slices.Delete(now, i, i+1), pressed
		}
		if len(now) >= transactions.MaxCalendarDays {
			return now, pressed
		}
		return normalDays(append(now, pressed)), pressed
	}
	from := anchor
	if from.IsZero() {
		if len(now) == 0 {
			return []time.Time{pressed}, pressed
		}
		from = nearestDay(now, pressed)
	}
	run := daysBetween(from, pressed)
	if !mod.ctrl {
		return run, from
	}
	seen := daySet(now)
	out := slices.Clone(now)
	for _, d := range run {
		if len(out) >= transactions.MaxCalendarDays {
			break
		}
		iso := d.Format(time.DateOnly)
		if !seen[iso] {
			seen[iso] = true
			out = append(out, d)
		}
	}
	return normalDays(out), from
}

// nearestDay returns the day in sorted days closest to target; ties pick the earlier day.
func nearestDay(days []time.Time, target time.Time) time.Time {
	best := days[0]
	bestDist := dayDistance(best, target)
	for _, d := range days[1:] {
		if dist := dayDistance(d, target); dist < bestDist {
			best, bestDist = d, dist
		}
	}
	return best
}

func dayDistance(a, b time.Time) int64 {
	diff := a.Unix()/86400 - b.Unix()/86400
	if diff < 0 {
		return -diff
	}
	return diff
}

// daysBetween returns every day from anchor to pressed (both included), capped at MaxCalendarDays
// starting from anchor toward pressed, and sorted ascending.
func daysBetween(anchor, pressed time.Time) []time.Time {
	step := 1
	if pressed.Before(anchor) {
		step = -1
	}
	var out []time.Time
	for d := anchor; ; d = d.AddDate(0, 0, step) {
		out = append(out, d)
		if d.Equal(pressed) || len(out) == transactions.MaxCalendarDays {
			break
		}
	}
	slices.SortFunc(out, func(a, b time.Time) int { return a.Compare(b) })
	return out
}

// isConsecutiveDays reports whether sorted unique days form one unbroken run of calendar days.
func isConsecutiveDays(days []time.Time) bool {
	if len(days) < 2 {
		return false
	}
	for i := 1; i < len(days); i++ {
		if !days[i].Equal(days[i-1].AddDate(0, 0, 1)) {
			return false
		}
	}
	return true
}

// chosenDayTitle names a multi-day selection: "Dec 4 to Dec 18" for an unbroken run, or "4 days".
func chosenDayTitle(ctx context.Context, days []time.Time, today time.Time) string {
	if isConsecutiveDays(days) {
		from, to := ends(ctx, design.DayAlone, days[0], days[len(days)-1], today)
		return i18n.T(ctx, "web.transactions.days", i18n.Str("from", from), i18n.Str("to", to))
	}
	return design.Plural(ctx, "web.transactions.cal.days", len(days))
}
