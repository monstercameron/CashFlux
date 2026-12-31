// SPDX-License-Identifier: MIT

package budgeting

import (
	"maps"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// EffectiveRolloverMode resolves b's active rollover mode for a household using
// householdMethod. Explicit reset, category, and pool modes override legacy
// flags and the Envelope methodology; empty or invalid values inherit from
// Rollover or Envelope, defaulting to RolloverReset.
func EffectiveRolloverMode(b domain.Budget, householdMethod Methodology) domain.RolloverMode {
	if b.RolloverMode != domain.RolloverInherit && b.RolloverMode.Valid() {
		return b.RolloverMode
	}
	if b.Rollover || householdMethod.Of(b) == MethodEnvelope {
		return domain.RolloverCategory
	}
	return domain.RolloverReset
}

// RolloverModeOn returns b's rollover mode on day, reading b.RolloverModeHistory
// with the same lookup rules as DirectionOn. Empty or invalid history entries
// fall back to EffectiveRolloverMode.
func RolloverModeOn(b domain.Budget, day time.Time, householdMethod Methodology) domain.RolloverMode {
	key, latest, earliest := day.Format(time.DateOnly), "", ""
	for from := range b.RolloverModeHistory {
		if earliest == "" || from < earliest {
			earliest = from
		}
		if from <= key && from > latest {
			latest = from
		}
	}
	var mode domain.RolloverMode
	switch {
	case latest != "":
		mode = b.RolloverModeHistory[latest]
	case earliest != "":
		mode = b.RolloverModeHistory[earliest]
	default:
		return EffectiveRolloverMode(b, householdMethod)
	}
	if mode == domain.RolloverInherit || !mode.Valid() {
		return EffectiveRolloverMode(b, householdMethod)
	}
	return mode
}

// ChangeRolloverMode updates b.RolloverMode from the start of the period
// containing day so earlier periods retain their previous mode. The legacy
// Rollover flag is kept in sync for explicit modes. When the effective mode at
// the period start is already unchanged, b is returned untouched so later
// history entries are never truncated.
func ChangeRolloverMode(b domain.Budget, next domain.RolloverMode, day time.Time, householdMethod Methodology, weekStart time.Weekday, payAnchor time.Time) domain.Budget {
	start, _ := RangeOn(b, day, weekStart, payAnchor)
	was := RolloverModeOn(b, start, householdMethod)
	if next == domain.RolloverInherit && b.RolloverMode == domain.RolloverInherit && len(b.RolloverModeHistory) == 0 {
		return b
	}
	probe := b
	probe.RolloverMode = next
	switch next {
	case domain.RolloverCategory:
		probe.Rollover = true
	case domain.RolloverReset, domain.RolloverPool:
		probe.Rollover = false
	}
	resolvedNext := EffectiveRolloverMode(probe, householdMethod)
	if was == next || was == resolvedNext {
		return b
	}
	b.RolloverMode = next
	b.Rollover = probe.Rollover
	startKey := start.Format(time.DateOnly)
	if !b.EffectiveFrom.IsZero() && !dateutil.DayStart(b.EffectiveFrom).Before(start) {
		b.RolloverModeHistory = nil
		return b
	}
	history := maps.Clone(b.RolloverModeHistory)
	maps.DeleteFunc(history, func(from string, _ domain.RolloverMode) bool { return from > startKey })
	if len(history) == 0 {
		prevKey := start.AddDate(0, 0, -1).Format(time.DateOnly)
		history = map[string]domain.RolloverMode{prevKey: was}
	}
	history[startKey] = resolvedNext
	if allRolloverModesMatch(history, resolvedNext) {
		b.RolloverModeHistory = nil
		return b
	}
	b.RolloverModeHistory = history
	return b
}

func allRolloverModesMatch(history map[string]domain.RolloverMode, want domain.RolloverMode) bool {
	for _, mode := range history {
		if mode != want {
			return false
		}
	}
	return true
}
