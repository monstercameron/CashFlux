// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/debounce"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/workspace"
)

// This bridge routes app/UI persistence through the SQLite-backed key-value stores
// (appstate → store.appkv / settingskv) so all data lives in the one SQLite dataset:
// it exports/imports as a unit and a wipe clears it (appkv) or preserves it
// (settingskv, for config). Reads transparently migrate any value still sitting in
// the browser store (IndexedDB, ex-localStorage) into SQLite on first access, so
// existing installs carry their state forward once. No localStorage is touched —
// the only non-SQLite store is browserstore (IndexedDB), used purely for migration.
//
// Intentional single-source exemptions
// ------------------------------------
// The dataset is the ONE shareable/hydratable state blob, so nearly everything routes
// through this bridge (or the store.Settings struct / Settings.Music checkpoint). A
// small, deliberate set of keys stays OUTSIDE the dataset in the browser store because
// they cannot or should not live inside the very thing they gate, secure, or index:
//
//   - Seed bootstrap gate — "cashflux:seeded". Read in app.hydrateDataset BEFORE the
//     dataset is imported to decide whether an absent/empty dataset means first-run
//     (seed the sample) or an intentional wipe (stay empty). It gates dataset creation,
//     so it can't be read from the dataset. (Contrast cashflux:sampleActive, which
//     merely DESCRIBES a loaded dataset and so lives in the dataset app KV.)
//   - Workspace registry — "cashflux:workspaces" and the "cashflux:ws-data:" /
//     "cashflux:sync-meta:" families. This is the INDEX of all datasets plus each
//     inactive workspace's bundled blob; a single dataset can't contain the registry
//     of every dataset (including itself).
//   - Lock gate config — "cashflux:applock". Must be readable before the (possibly
//     encrypted) dataset can be decrypted, to decide whether to show the passcode gate
//     at all. A lock config sealed inside the thing it locks is unreachable.
//   - Device-bound security material — "cashflux:webauthn-credid/salt/vault" (a passkey
//     bound to THIS authenticator), "cashflux:member-pins" (device access control), the
//     encrypted credential vault, and the per-install artifact salt ("cf.artifactSalt").
//     These are scoped to this device/authenticator and must not travel in a shared blob.
//   - Sync identity/transport — "cashflux:sync-device-id/status/queue". Per-device
//     transport bookkeeping, not user content; sharing it across clients is meaningless.
//   - Device presentation — budget density and rail collapse choices. Independent,
//     encrypted records with frozen server/account/workspace keys; a chrome click
//     does not mutate, export or sync the household dataset.
//
// Two more categories are NOT exemptions — the state DOES live in the dataset, with a
// browser-store copy kept only as a fast device-local cache:
//   - Music playback — the high-frequency live position streams to browserstore
//     ("cashflux:muzak-pos", …) but is folded into Settings.Music at coarse checkpoints
//     (app.checkpointMusic), so the durable state travels with the dataset.
//   - Artifact bytes — binary blobs live in the "cashflux-artifacts" IndexedDB store to
//     keep the JSON dataset under the storage quota, but they are referenced by the
//     dataset and round-trip through export/import.

// kvGet returns the persisted value for key (empty when absent), preferring SQLite
// and migrating a legacy browser-store value into it on first read.
func kvGet(key string) string {
	if isChromePreference(key) {
		return chromePreferenceGet(key)
	}
	if app := appstate.Default; app != nil {
		if v, ok := app.GetKV(key); ok {
			return v
		}
		if val, ok := browserstore.Get(key); ok {
			carryOver(app, "appkv", key, val)
			return val
		}
		return ""
	}
	return browserstore.GetString(key)
}

// oldCopy is a value of the browser store that is in the dataset too, but perhaps not on the disk.
type oldCopy struct {
	app      *appstate.App
	key, val string
	through  uint64 // the place among the changes where the dataset got it
}

var oldCopies []oldCopy

// carryOver moves a value of the browser store into the dataset. Nobody did anything, somebody only read
// it, so it is one commit without an entry in the history, and with that no step to undo: undoing it
// would lose the value and leave the change that the person meant (#708). The old copy goes when the
// dataset is saved, in ForgetOldCopies. Until then a start without that save finds it and moves it again.
func carryOver(app *appstate.App, table, key, val string) {
	raw, err := json.Marshal(val)
	if err == nil {
		var at uint64
		if at, err = app.Store().ChangeCursor(); err == nil {
			at, err = app.Store().CommitAt(context.Background(), at, []store.RecordChange{{Table: table, ID: key, After: raw}})
		}
		if err == nil {
			oldCopies = append(oldCopies, oldCopy{app, key, val, at})
			return
		}
	}
	app.Log().Warn("a value of the browser store could not be moved into the dataset", "key", key, "err", err)
}

// ForgetOldCopies removes the old copies of what the dataset of app holds on the disk: everything up to
// the given place among its changes.
func ForgetOldCopies(app *appstate.App, through uint64) {
	var waiting []oldCopy
	for _, c := range oldCopies {
		switch {
		case c.app != app: // that dataset is closed, and nobody knows whether it was saved
		case c.through > through:
			waiting = append(waiting, c)
		default:
			if now, err := protected(c.key); err == nil && now == c.val {
				browserstore.Remove(c.key)
			}
		}
	}
	oldCopies = waiting
}

// kvSet persists key→val into SQLite. Before the store is ready (very early boot)
// it falls back to the browser store; the next read migrates it in.
func kvSet(key, val string) {
	if app := appstate.Default; app != nil {
		_ = app.SetKV(key, val)
		return
	}
	browserstore.Set(key, val)
}

func kvDelete(key string) {
	if app := appstate.Default; app != nil {
		_ = app.DeleteKV(key)
	}
	browserstore.Remove(key)
}

// KVGet/KVSet/KVDelete are the exported bridge for other wasm packages (app, screens).
func KVGet(key string) string { return kvGet(key) }
func KVSet(key, val string)   { kvSet(key, val) }
func KVDelete(key string)     { kvDelete(key) }

// SettingKVGet/SettingKVSet/SettingKVDelete persist config & preferences into the
// SQLite dataset's PRESERVED settings KV (theme, fonts, language, prefs, muzak, …):
// in SQLite like everything else, but survives a wipe.
func SettingKVGet(key string) string {
	if isChromePreference(key) {
		return chromePreferenceGet(key)
	}
	if app := appstate.Default; app != nil {
		if v, ok := app.GetSettingKV(key); ok {
			return v
		}
		if val, ok := browserstore.Get(key); ok {
			carryOver(app, "settingskv", key, val)
			return val
		}
		return ""
	}
	return browserstore.GetString(key)
}

func SettingKVSet(key, val string) {
	if isChromePreference(key) {
		chromePreferenceSet(key, val)
		return
	}
	if app := appstate.Default; app != nil {
		_ = app.SetSettingKV(key, val)
		// A SetSettingKV write only lands in the in-memory SQLite dataset; it reaches
		// durable storage (IndexedDB) on the 4s autosave tick or on pagehide. A reload
		// inside that window silently DROPPED the change — the classic "set Light, reload
		// a second later, boots Dark again" data-loss (and every other settings write:
		// alert toggles, quiet hours, fonts, language, digest cadence…). Flush an
		// immediate persist so the write is ISSUED right away and its async IndexedDB
		// commit has time to land before any quick reload. Debounced (trailing edge) so a
		// burst — a language-pack seed loop, a theme-editor drag committing several
		// tokens — coalesces one full serialize per burst instead of one per write.
		flushSettingsPersist()
		return
	}
	browserstore.Set(key, val)
}

// settingsPersistKey names the coalesced settings-flush debounce.
const settingsPersistKey = "uistate:settings-persist"

// settingsPersistWindow is how long a burst of settings writes coalesces for.
const settingsPersistWindow = 250 * time.Millisecond

// moreSinceLeadingPersist records whether further settings writes arrived after
// the leading-edge persist of the current burst, so the trailing flush is paid
// for only when it has something new to write.
var moreSinceLeadingPersist bool

// flushSettingsPersist makes a settings write durable.
//
// It is LEADING edge with a trailing catch-up. A trailing-only debounce left a
// real data-loss window (RH-PERSIST1): the write landed in the in-memory dataset
// at once but did not reach IndexedDB for 250ms, so a user who changed a
// preference and reloaded within a quarter-second silently got the old value
// back — measured at 2 losses in 3 attempts with a 50ms gap. Persisting on the
// FIRST write of a burst closes that window: the single write a user actually
// makes is durable immediately.
//
// The debounce is kept for what it was for — a language-pack seed loop or a
// theme-editor drag committing many tokens should not pay one full serialize per
// write — but now only fires when writes continued past the leading persist, so
// a burst costs two serializes rather than one per write, and a lone write costs
// exactly one.
//
// RequestPersist is a no-op until the app wires the autosave hook, so calling
// this during very early boot (before startDatasetAutosave) is safe.
func flushSettingsPersist() {
	if debounce.Pending(settingsPersistKey) {
		// Mid-burst: the leading persist already ran; note that it is now stale and
		// extend the quiet window.
		moreSinceLeadingPersist = true
		debounce.Call(settingsPersistKey, settingsPersistWindow, trailingSettingsPersist)
		return
	}
	moreSinceLeadingPersist = false
	RequestPersist()
	debounce.Call(settingsPersistKey, settingsPersistWindow, trailingSettingsPersist)
}

// SettingKVSetDeferred writes a setting WITHOUT the leading-edge dataset export.
//
// The leading edge exists for settings whose loss a user would notice and blame
// on the app: set Light, reload a second later, boots Dark. It costs one full
// dataset serialise per write — about half a second on a household with a few
// thousand transactions, on the main thread.
//
// Menu chrome is not that class of setting. Which folders are open and whether
// the rail is collapsed are arrangements of the furniture: they are written on
// every click, nobody reloads within a quarter-second of opening a folder to
// check the state stuck, and losing one is invisible. Paying a full serialise per
// click for that made opening a folder take about a second (measured 1.07s, of
// which the exports were nearly all of it).
//
// So this takes the trailing edge only. The write reaches the in-memory dataset
// immediately and durable storage on the debounce, the autosave tick, or the
// pagehide flush — all of which already exist.
func SettingKVSetDeferred(key, val string) {
	if isChromePreference(key) {
		chromePreferenceSet(key, val)
		return
	}
	if app := appstate.Default; app != nil {
		_ = app.SetSettingKV(key, val)
		moreSinceLeadingPersist = true
		debounce.Call(settingsPersistKey, settingsPersistWindow, trailingSettingsPersist)
		return
	}
	browserstore.Set(key, val)
}

// Chrome choices are intentionally outside portable household data. Their keys
// include the page's frozen server/account/workspace tuple even in legacy profiles
// whose physical IndexedDB database is shared by several accounts.
func isChromePreference(key string) bool {
	return key == budgetDensityStoreID || key == "cashflux:rail-collapsed" || key == "cashflux:rail-tool-groups"
}

type chromePreference struct {
	app            *appstate.App
	value          string
	version, saved uint64
	running        bool
	err            error
	waiters        []func(error)
}

var chromePreferences = map[string]*chromePreference{}
var chromeScopeApp *appstate.App
var chromeScope string

func chromePreferenceKey(key string) string {
	if chromeScope == "" || chromeScopeApp != appstate.Default {
		var registry workspace.Registry
		_ = json.Unmarshal([]byte(browserstore.GetString("cashflux:workspaces")), &registry)
		if registry.ActiveID == "" {
			registry.ActiveID = "default"
		}
		tuple, _ := json.Marshal([]string{LoadPrefs().ServerURL, browserstore.GetString("cashflux:auth:user-id"), registry.ActiveID})
		chromeScope = fmt.Sprintf("%x", sha256.Sum256(tuple))
		chromeScopeApp = appstate.Default
	}
	return "cashflux:ui-preference:" + chromeScope + ":" + key
}

func chromePreferenceGet(key string) string {
	storageKey := chromePreferenceKey(key)
	if pending := chromePreferences[storageKey]; pending != nil && pending.app == appstate.Default {
		return pending.value
	}
	if v, ok := browserstore.Get(storageKey); ok {
		return v
	}
	// Read old dataset preferences without mutating SQL during render. Keep the
	// source intact until an explicit choice supersedes it in the scoped store.
	if app := appstate.Default; app != nil {
		if v, ok := app.GetSettingKV(key); ok {
			return v
		}
		if v, ok := app.GetKV(key); ok {
			return v
		}
	}
	return browserstore.GetString(key)
}

func chromePreferenceSet(key, value string) {
	storageKey := chromePreferenceKey(key)
	p := chromePreferences[storageKey]
	if p == nil || p.app != appstate.Default {
		p = &chromePreference{app: appstate.Default}
		chromePreferences[storageKey] = p
	}
	p.value, p.version = value, p.version+1
	// A timer, rather than a goroutine alone, yields the JS event handler.
	time.AfterFunc(time.Millisecond, func() { writeChromePreference(storageKey, p) })
}

func writeChromePreference(key string, p *chromePreference) {
	if p.running || p.saved == p.version || p.app != appstate.Default || chromePreferences[key] != p {
		return
	}
	p.running = true
	version, value := p.version, p.value
	browserstore.SetSecure(key, value, func(err error) {
		p.running, p.err = false, err
		if p.app != appstate.Default || chromePreferences[key] != p {
			return
		}
		if err != nil {
			ReportPersistFailure(key, func() { time.AfterFunc(time.Millisecond, func() { writeChromePreference(key, p) }) })
		} else {
			p.saved = version
			if p.saved != p.version {
				time.AfterFunc(time.Millisecond, func() { writeChromePreference(key, p) })
				return
			}
			ClearPersistFailure(key)
		}
		waiters := p.waiters
		p.waiters = nil
		for _, done := range waiters {
			done(err)
		}
	})
}

func retryChromePreferences() {
	for key, p := range chromePreferences {
		if p.app == appstate.Default && p.err != nil && !p.running {
			p.err = nil
			time.AfterFunc(time.Millisecond, func() { writeChromePreference(key, p) })
		}
	}
}

// RequestPreferenceDurable waits for current presentation writes. The feedback
// surface combines this result with dataset durability before reporting success.
func RequestPreferenceDurable(done func(error)) {
	remaining := 1
	var firstError error
	finish := func(err error) {
		if firstError == nil {
			firstError = err
		}
		remaining--
		if remaining == 0 {
			done(firstError)
		}
	}
	for _, p := range chromePreferences {
		if p.app != appstate.Default || p.saved == p.version {
			continue
		}
		remaining++
		if p.err != nil && !p.running {
			finish(p.err)
		} else {
			p.waiters = append(p.waiters, finish)
		}
	}
	finish(nil)
}

// trailingSettingsPersist writes the tail of a burst, and nothing at all when the
// leading-edge persist already covered every write.
func trailingSettingsPersist() {
	if moreSinceLeadingPersist {
		moreSinceLeadingPersist = false
		RequestPersist()
	}
}

// FlushPendingSettingsPersist runs a still-pending settings persist NOW. The app
// calls it from the page-teardown handlers (pagehide, and visibilitychange once
// the page is hidden) so a burst caught mid-coalesce is not lost to the reload.
//
// It is a safety net, not the primary guarantee: an IndexedDB transaction opened
// while the page is unloading is not promised to commit, which is why
// flushSettingsPersist persists on the leading edge instead of relying on this.
func FlushPendingSettingsPersist() {
	if debounce.Flush(settingsPersistKey) {
		trailingSettingsPersist()
	}
}

func SettingKVDelete(key string) {
	if app := appstate.Default; app != nil {
		_ = app.DeleteSettingKV(key)
	}
	browserstore.Remove(key)
}
