// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"strconv"
	"syscall/js"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/CashFlux/internal/viewcache"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// revKey identifies the app, stored-data revision, and browser-preference revision.
// Store revisions are per database, so two App instances can share a revision.
// Preferences also affect computed views without necessarily changing the store.
// Append all remaining inputs (scope, date window, clock day) before caching.
func revKey(app *appstate.App) string {
	if app == nil {
		return "none:" + strconv.Itoa(uistate.CurrentDataRevision())
	}
	return strconv.FormatUint(app.InstanceID(), 10) + ":" +
		strconv.FormatUint(app.Rev(), 10) + ":" + strconv.Itoa(uistate.CurrentDataRevision())
}

// newViewCache bounds retained page models. Heavy indexes can request capacity one;
// smaller models default to eight recent contexts so scope changes stay warm.
func newViewCache[T any](capacity ...int) *viewcache.Cache[string, T] {
	limit := 8
	if len(capacity) > 0 {
		limit = capacity[0]
	}
	return viewcache.New[string, T](limit)
}

// useAfterSettle returns false on a component's first paint and true ~300ms later (past
// the 160ms route cross-fade), via a browser timer. Gate a page's heavy secondary / below-
// the-fold content on it so the primary content paints immediately on mount and the
// rest fills in once the page has settled — keeping expensive work (full-transaction
// scans, chart builds, long lists) off the mount critical path. `key` just names the
// deferral for the effect's dependency; hooks stay unconditional either way.
func useAfterSettle(key string) bool {
	return useAfterDelay(key, 300*time.Millisecond)
}

// useAfterDelay is useAfterSettle with a chosen delay. A caller that wants a loading
// state held long enough to read uses a longer one.
func useAfterDelay(key string, delay time.Duration) bool {
	_ = key // descriptive only
	ready := ui.UseState(false)
	cancel := ui.UseRef[func()](nil)
	// Armed during render, once per mount. A mount effect used to arm it, and the
	// framework drops such an effect when a second render lands before it runs: on
	// a slow device the deferred content then never appeared.
	if !ready.Get() && cancel.Get() == nil {
		cancel.Set(afterSettleTimer(delay, func() { ready.Set(true) }))
	}
	ui.UseEffect(func() func() {
		return func() {
			if stop := cancel.Get(); stop != nil {
				stop()
			}
		}
	}, "settle-cleanup")
	return ready.Get()
}

func afterSettleTimer(delay time.Duration, settled func()) func() {
	active := true
	var callback js.Func
	callback = js.FuncOf(func(js.Value, []js.Value) any {
		if active {
			active = false
			settled()
		}
		callback.Release()
		return nil
	})
	timer := js.Global().Call("setTimeout", callback, delay.Milliseconds())
	return func() {
		if !active {
			return
		}
		active = false
		js.Global().Call("clearTimeout", timer)
		callback.Release()
	}
}

// renderQueue delegates to uistate.RenderQueue so background state writes in
// screens return to a browser macrotask before updating UI state.
type renderQueue struct{ q uistate.RenderQueue }

func (q *renderQueue) post(fn func()) { q.q.Post(fn) }
func (q *renderQueue) close()         { q.q.Close() }

// memoByRev shares one computation across tiles and keeps recently used scopes
// warm. Keys must begin with revKey and include all remaining calculation inputs.
func memoByRev[T any](cache *viewcache.Cache[string, T], key string, compute func() T) T {
	return cache.GetOrCompute(key, compute)
}
