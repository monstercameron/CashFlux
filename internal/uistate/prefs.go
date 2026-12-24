// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"encoding/json"
	"reflect"
	"sync"
	"syscall/js"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/GoWebComponents/v8/state"
)

const (
	prefsAtomID  = "app:prefs"
	prefsStoreID = "cashflux:prefs"
)

// UsePrefs returns the shared display-preferences atom, seeded from the active
// dataset. Calendar writers use SetPrefs so stored period state migrates first.
func UsePrefs() state.Atom[prefs.Prefs] {
	a := state.UseAtom(prefsAtomID, loadPrefs())
	capturedPrefs = a
	prefsCaptured = true
	return a
}

var (
	capturedPrefs state.Atom[prefs.Prefs]
	prefsCaptured bool
)

// CurrentPrefs returns the live preferences from the captured atom, for global
// callbacks (keyboard shortcuts / command palette) that can't call the UsePrefs
// hook. Falls back to the persisted prefs before the first render.
func CurrentPrefs() prefs.Prefs {
	if prefsCaptured {
		return capturedPrefs.Get()
	}
	return loadPrefs()
}

// SetPrefs writes preferences from outside a component render and persists +
// applies them. Routes through the captured atom so the change re-renders
// subscribers; a hook call from such a callback would panic.
func SetPrefs(p prefs.Prefs) error {
	p = p.Normalize()
	old := loadPrefs()
	if err := PersistPrefs(p); err != nil {
		return err
	}
	if prefsCaptured {
		capturedPrefs.Set(p)
	}
	ApplyPrefs(p)
	if old.WeekStart != p.WeekStart || old.PayCycleAnchor != p.PayCycleAnchor {
		BumpDataRevision()
	}
	return nil
}

// followPrefs takes over preferences that the kernel has written, such as the income of the budgets
// after two categories were merged. Without it the next change here would write the old ones back.
func followPrefs() {
	invalidatePrefsCache()
	if now := loadPrefs(); prefsCaptured && !reflect.DeepEqual(now, capturedPrefs.Get()) {
		capturedPrefs.Set(now)
	}
}

// PersistPrefs migrates period state and saves preferences together in the active
// dataset, then requests its normal durable save. It returns errors before any
// caller publishes a new calendar grid. Before hydration it uses the KV bridge.
func PersistPrefs(p prefs.Prefs) error {
	if a := appstate.Default; a != nil {
		if err := a.SaveBudgetPeriodPreferences(p); err != nil {
			return err
		}
		invalidatePrefsCache()
		flushSettingsPersist()
		return nil
	}
	data, err := json.Marshal(p.Normalize())
	if err != nil {
		return err
	}
	SettingKVSet(prefsStoreID, string(data))
	// Our own write must be visible to the very next read, TTL or not.
	invalidatePrefsCache()
	return nil
}

// LoadPrefs returns the persisted preferences directly (without the atom), for
// one-shot application at boot before any component mounts.
func LoadPrefs() prefs.Prefs { return loadPrefs() }

// ApplyPrefs reflects the appearance preferences onto the document root so CSS
// can react: a data-theme attribute (resolving "system" to the OS setting) and
// the --accent custom property. Density and display scale are owned by the theme
// engine (see ApplyTheme), which sets data-density and --ui-scale; ApplyPrefs no
// longer touches them, so the two systems can't fight. Call it on boot and
// whenever the preferences change.
func ApplyPrefs(p prefs.Prefs) {
	p = p.Normalize()
	document := js.Global().Get("document")
	if document.IsNull() || document.IsUndefined() {
		return
	}
	root := document.Get("documentElement")
	if root.IsNull() || root.IsUndefined() {
		return
	}
	root.Call("setAttribute", "data-theme", resolveTheme(p.Theme))
	root.Call("setAttribute", "data-wonder", string(p.Motion))
	root.Get("style").Call("setProperty", "--accent", p.Accent)
	// WONDER: motion level drives data-wonder on <html>, which keys all
	// CSS WONDER tokens (--wonder-on, durations, etc.). "full" keeps the
	// default :root values, so we omit the attribute when full to let the
	// stylesheet's defaults win — identical visual result, cleaner DOM.
	switch p.Motion {
	case prefs.MotionOff, prefs.MotionSubtle:
		root.Call("setAttribute", "data-wonder", string(p.Motion))
	default:
		root.Call("removeAttribute", "data-wonder")
	}
}

// resolveTheme turns the theme preference into a concrete "dark"/"light" value,
// consulting the OS color-scheme for "system".
func resolveTheme(t prefs.Theme) string {
	if t == prefs.ThemeSystem {
		if js.Global().Get("matchMedia").Type() != js.TypeFunction {
			return string(prefs.ThemeDark)
		}
		m := js.Global().Call("matchMedia", "(prefers-color-scheme: light)")
		if !m.IsNull() && !m.IsUndefined() && m.Get("matches").Bool() {
			return "light"
		}
		return "dark"
	}
	return string(t)
}

// prefsCache memoizes the last read for a very short window.
//
// loadPrefs costs a SQLite query plus a JSON unmarshal, and it is on paths that
// call it many times over: internal/app alone has ~30 call sites, several of which
// run per render and per sync event (BackendActive() is checked at the top of
// nearly every sync function). A single user interaction therefore re-read and
// re-parsed the same bytes dozens of times. On a fast machine that is invisible;
// on a throttled ARM64 laptop it is the difference between a frame and a stall.
//
// The window is deliberately tiny. Preferences can also be changed in ANOTHER TAB,
// which writes to the shared store without this process knowing, so an unbounded
// cache would let two tabs disagree indefinitely. A quarter second collapses the
// storm inside one render or handler — which is the whole cost — while keeping
// cross-tab staleness below what anyone can perceive. Our own writes invalidate it
// immediately (see PersistPrefs), so a change made HERE is never stale at all.
//
// The memo belongs to one state of one household. Boot, unlocking and switching workspaces load
// another one within the quarter second, and the preferences read before that are not its own: the
// next change would write them over the saved ones.
var (
	prefsCacheApp   *appstate.App
	prefsCacheRev   uint64
	prefsCacheMu    sync.Mutex
	prefsCacheVal   prefs.Prefs
	prefsCacheAt    time.Time
	prefsCacheApp   *appstate.App
	prefsCacheRev   uint64
	prefsCacheValid bool
)

// prefsCacheTTL bounds how long a memoized read may be reused.
const prefsCacheTTL = 250 * time.Millisecond

// invalidatePrefsCache drops the memo. Called whenever this process writes prefs,
// so a caller never reads back something it just replaced.
func invalidatePrefsCache() {
	prefsCacheMu.Lock()
	prefsCacheApp = nil
	prefsCacheRev = 0
	prefsCacheValid = false
	prefsCacheMu.Unlock()
}

// loadPrefs reads saved preferences from the dataset's settings KV, falling back
// to defaults when absent or invalid. The result is always normalized.
//
// The short memo is bound to the active *appstate.App and its store revision,
// and pre-init reads (appstate.Default == nil) are never cached, so switching,
// importing, or unlocking a household immediately reads that household's own
// preferences instead of returning stale defaults cached during boot or unlock.
func loadPrefs() prefs.Prefs {
	app := appstate.Default
	if app == nil {
		return readPrefs()
	}
	rev := app.Rev()

	prefsCacheMu.Lock()
	if prefsCacheValid && prefsCacheApp == app && prefsCacheRev == rev && time.Since(prefsCacheAt) < prefsCacheTTL {
		p := prefsCacheVal
		prefsCacheMu.Unlock()
		return p
	}
	prefsCacheMu.Unlock()

	p := readPrefs()

	if appstate.Default == app && app.Rev() == rev {
		prefsCacheMu.Lock()
		prefsCacheVal, prefsCacheAt, prefsCacheApp, prefsCacheRev, prefsCacheValid = p, time.Now(), app, rev, true
		prefsCacheMu.Unlock()
	}
	return p
}

// readPrefs is the uncached read — the actual store hit and parse.
func readPrefs() prefs.Prefs {
	raw := SettingKVGet(prefsStoreID)
	if raw == "" {
		return prefs.Default()
	}
	var p prefs.Prefs
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return prefs.Default()
	}
	return p.Normalize()
}
