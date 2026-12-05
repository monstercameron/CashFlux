// SPDX-License-Identifier: MIT

//go:build js && wasm

// Package uistate holds small pieces of shared, cross-screen UI state backed by
// framework atoms (e.g. the dashboard time window). It bridges the pure logic
// packages (internal/period) and the view layer without either the app shell or
// the screens owning the state, so they stay in sync through one source of truth.
package uistate

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/period"
	"github.com/monstercameron/GoWebComponents/v8/state"
)

const (
	periodAtomID  = "dashboard:period"
	periodStoreID = "cashflux:period-res"
)

// defaultWindow is the initial dashboard selection. It restores the full
// persisted window (resolution + From/To anchors) when a recent one is stored,
// so /reports reopens on the last-viewed period after a hard reload. When no
// persisted window exists, is stale (>366 days old), or is malformed it falls
// back to the current period at the saved resolution — the prior behaviour.
func defaultWindow() period.Window {
	now := time.Now()
	if w, ok := LoadPeriodWindow(now); ok {
		// Honour the user's week-start preference even if it changed since the
		// window was saved.
		return w.WithWeekStart(loadPrefs().WeekStartWeekday())
	}
	return period.NewWindow(loadResolution(), now, loadPrefs().WeekStartWeekday())
}

var (
	lastPeriodAtom   state.Atom[period.Window]
	hasLastPeriod    bool
	lastPeriodWindow period.Window
)

// UsePeriod returns the shared dashboard time-window atom. Every component that
// reads it re-renders when the window changes, so the top-bar control and the
// dashboard widgets stay in lockstep.
func UsePeriod() state.Atom[period.Window] {
	a := state.UseAtom(periodAtomID, defaultWindow())
	lastPeriodAtom = a
	hasLastPeriod = true
	lastPeriodWindow = a.Get()
	return a
}

// CurrentPeriod returns the most recently observed period window without
// invoking a hook, for global shortcuts and command-palette labels (#120).
func CurrentPeriod() period.Window {
	if hasLastPeriod {
		return lastPeriodWindow
	}
	return defaultWindow()
}

// ShiftPeriod moves the active period window by delta steps (e.g. -1 or +1)
// from a keyboard shortcut outside a component render (#120).
func ShiftPeriod(delta int) {
	if !hasLastPeriod {
		return
	}
	next := lastPeriodAtom.Get().Shift(delta)
	lastPeriodWindow = next
	SetPeriod(lastPeriodAtom, next)
}

// PersistResolution saves the dashboard resolution so the user's preferred
// granularity survives reloads.
func PersistResolution(r period.Resolution) {
	if !r.Valid() {
		return
	}
	kvSet(periodStoreID, string(r))
}

// loadResolution reads the saved resolution, defaulting to Month when absent or
// invalid.
func loadResolution() period.Resolution {
	raw := kvGet(periodStoreID)
	if raw == "" {
		return period.Month
	}
	if r := period.Resolution(raw); r.Valid() {
		return r
	}
	return period.Month
}
