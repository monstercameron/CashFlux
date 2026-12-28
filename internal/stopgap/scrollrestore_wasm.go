// SPDX-License-Identifier: MIT

//go:build js && wasm

package stopgap

import (
	"sync"
	"syscall/js"
	"time"
)

var (
	scrollInitOnce sync.Once
	origScrollTo   js.Value
	scrollToWrap   js.Func
	cancelListener js.Func
	rafCallback    js.Func
	rafID          js.Value
	rafHasID       bool
	rafMu          sync.Mutex
	rafPendingFn   func()
	fallbackTimer  *time.Timer
	winRestorer    *scrollRestorer
)

func locationKey() string {
	loc := js.Global().Get("location")
	if loc.IsUndefined() || loc.IsNull() {
		return ""
	}
	return loc.Get("pathname").String() + loc.Get("search").String()
}

func readMaxScrollY() (float64, bool) {
	win := js.Global()
	if win.IsUndefined() || win.IsNull() {
		return 0, false
	}
	doc := win.Get("document")
	if doc.IsUndefined() || doc.IsNull() {
		return 0, false
	}
	el := doc.Get("documentElement")
	if el.IsUndefined() || el.IsNull() {
		return 0, false
	}
	return el.Get("scrollHeight").Float() - win.Get("innerHeight").Float(), true
}

func isPageFilling() bool {
	doc := js.Global().Get("document")
	if doc.IsUndefined() || doc.IsNull() {
		return false
	}
	return !doc.Call("querySelector", `[data-row-room], main [aria-busy="true"]`).IsNull()
}

func scheduleScrollFrame(fn func()) {
	win := js.Global()
	rafMu.Lock()
	rafPendingFn = fn
	hasRAF := !win.IsUndefined() && !win.IsNull() && win.Get("requestAnimationFrame").Type() == js.TypeFunction
	if hasRAF {
		id := win.Call("requestAnimationFrame", rafCallback)
		rafID = id
		rafHasID = true
		rafMu.Unlock()
		return
	}
	if fallbackTimer != nil {
		fallbackTimer.Stop()
	}
	fallbackTimer = time.AfterFunc(16*time.Millisecond, func() {
		rafMu.Lock()
		next := rafPendingFn
		rafPendingFn = nil
		fallbackTimer = nil
		rafMu.Unlock()
		if next != nil {
			next()
		}
	})
	rafMu.Unlock()
}

func cancelScrollFrame() {
	rafMu.Lock()
	rafPendingFn = nil
	hadRAF := rafHasID
	id := rafID
	rafHasID = false
	if fallbackTimer != nil {
		fallbackTimer.Stop()
		fallbackTimer = nil
	}
	rafMu.Unlock()
	if hadRAF {
		win := js.Global()
		if !win.IsUndefined() && !win.IsNull() && win.Get("cancelAnimationFrame").Type() == js.TypeFunction {
			win.Call("cancelAnimationFrame", id)
		}
	}
}

func initScrollRestore() {
	scrollInitOnce.Do(func() {
		win := js.Global()
		if win.IsUndefined() || win.IsNull() || win.Get("addEventListener").Type() != js.TypeFunction {
			return
		}
		orig := win.Get("scrollTo")
		if orig.Type() != js.TypeFunction {
			return
		}
		origScrollTo = orig
		rafCallback = js.FuncOf(func(js.Value, []js.Value) any {
			rafMu.Lock()
			rafHasID = false
			next := rafPendingFn
			rafPendingFn = nil
			rafMu.Unlock()
			if next != nil {
				next()
			}
			return nil
		})
		winRestorer = &scrollRestorer{
			now:           time.Now,
			currentKey:    locationKey,
			readMaxY:      readMaxScrollY,
			readY:         func() float64 { return win.Get("scrollY").Float() },
			isFilling:     isPageFilling,
			hurry:         drawForReturn,
			applyScroll:   func(x, y float64) { origScrollTo.Invoke(x, y) },
			scheduleFrame: scheduleScrollFrame,
			cancelFrame:   cancelScrollFrame,
		}
		// Router restores its exact saved scroll position synchronously during popstate while the
		// page is still loading or mounting progressive rows, so Chromium clamps it or lands on
		// placeholder-spaced rows. Capture any scrollTo(x, y) that is clamped or arrives while the
		// page is still filling and replay it once loading/mounting finishes.
		scrollToWrap = js.FuncOf(func(_ js.Value, args []js.Value) any {
			releasePageHeight() // the position was saved, and the next page is as high as it is
			if len(args) >= 2 && args[0].Type() == js.TypeNumber && args[1].Type() == js.TypeNumber {
				if winRestorer.onScrollTo(args[0].Float(), args[1].Float()) {
					return nil
				}
			}
			callArgs := make([]any, len(args))
			for i, a := range args {
				callArgs[i] = a
			}
			return origScrollTo.Invoke(callArgs...)
		})
		win.Set("scrollTo", scrollToWrap)
		cancelListener = js.FuncOf(func(_ js.Value, args []js.Value) any {
			if len(args) > 0 && args[0].Get("type").String() == "scroll" {
				winRestorer.onScrolled(win.Get("scrollY").Float())
				return nil
			}
			winRestorer.onUserScroll()
			return nil
		})
		for _, ev := range []string{"wheel", "touchmove", "touchstart", "pointerdown", "mousedown", "keydown", "scroll"} {
			win.Call("addEventListener", ev, cancelListener)
		}
	})
}

// TrackPageScroll installs the one-time clamped-scroll replay wrapper and drops any pending
// scroll left over from a previous route. When nothing is pending it performs no JS reads.
//
// Temporary until GoWebFrameWerks router defers popstate scroll restoration until after async
// page content commits: https://github.com/monstercameron/CashFlux/issues/295
func TrackPageScroll() {
	initScrollRestore()
	if winRestorer != nil {
		winRestorer.trackRoute()
	}
}

// TryRestoreScroll schedules at most one animation-frame check to replay a pending clamped Back
// scroll position. When nothing is pending it returns immediately with no JS calls.
//
// Temporary until GoWebFrameWerks router defers popstate scroll restoration:
// https://github.com/monstercameron/CashFlux/issues/295
func TryRestoreScroll() {
	if winRestorer != nil {
		winRestorer.requestCheck()
	}
}
