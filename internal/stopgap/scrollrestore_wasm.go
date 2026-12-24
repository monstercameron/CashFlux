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
	scrollMu       sync.Mutex
	scrollTimer    *time.Timer
	origScrollTo   js.Value
	pendingScroll  struct {
		key    string
		x, y   float64
		tries  int
		active bool
	}
	scrollToWrap   js.Func
	cancelListener js.Func
)

const (
	maxRestoreTries = 200
	restoreStepWait = 25 * time.Millisecond
)

func locationKey() string {
	loc := js.Global().Get("location")
	if loc.IsUndefined() || loc.IsNull() {
		return ""
	}
	return loc.Get("pathname").String() + loc.Get("search").String()
}

func stopScrollTimer() {
	scrollMu.Lock()
	defer scrollMu.Unlock()
	if scrollTimer != nil {
		scrollTimer.Stop()
		scrollTimer = nil
	}
}

func cancelPendingScroll() {
	pendingScroll.active = false
	stopScrollTimer()
}

func scheduleRestoreScroll() {
	scrollMu.Lock()
	defer scrollMu.Unlock()
	if scrollTimer != nil || !pendingScroll.active {
		return
	}
	scrollTimer = time.AfterFunc(restoreStepWait, func() {
		scrollMu.Lock()
		scrollTimer = nil
		scrollMu.Unlock()
		TryRestoreScroll()
	})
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
		// Router restores its exact saved scroll position synchronously during popstate while the
		// page is still a short skeleton or mid-stage, so Chromium clamps it to 0. Capture any
		// scrollTo(x, y) whose target exceeds the current scrollHeight and replay it once the
		// page finishes growing.
		scrollToWrap = js.FuncOf(func(_ js.Value, args []js.Value) any {
			if len(args) >= 2 && args[0].Type() == js.TypeNumber && args[1].Type() == js.TypeNumber {
				x, y := args[0].Float(), args[1].Float()
				if y > 0 {
					doc := win.Get("document")
					if !doc.IsUndefined() && !doc.IsNull() {
						if el := doc.Get("documentElement"); !el.IsUndefined() && !el.IsNull() {
							maxY := el.Get("scrollHeight").Float() - win.Get("innerHeight").Float()
							if maxY+4 < y {
								pendingScroll.key = locationKey()
								pendingScroll.x = x
								pendingScroll.y = y
								pendingScroll.tries = 0
								pendingScroll.active = true
								scheduleRestoreScroll()
								return nil
							}
						}
					}
					cancelPendingScroll()
				} else {
					cancelPendingScroll()
				}
			}
			callArgs := make([]any, len(args))
			for i, a := range args {
				callArgs[i] = a
			}
			return origScrollTo.Invoke(callArgs...)
		})
		win.Set("scrollTo", scrollToWrap)
		cancelListener = js.FuncOf(func(js.Value, []js.Value) any {
			cancelPendingScroll()
			return nil
		})
		for _, ev := range []string{"wheel", "touchmove", "touchstart", "pointerdown", "mousedown", "keydown"} {
			win.Call("addEventListener", ev, cancelListener)
		}
	})
}

// TrackPageScroll installs the one-time clamped-scroll replay wrapper and drops any pending
// scroll left over from a previous route.
//
// Temporary until GoWebFrameWerks router defers popstate scroll restoration until after async
// page content commits: https://github.com/monstercameron/CashFlux/issues/295
func TrackPageScroll() {
	initScrollRestore()
	if pendingScroll.active && locationKey() != pendingScroll.key {
		cancelPendingScroll()
	}
}

// TryRestoreScroll replays a pending clamped Back scroll position once document scrollHeight
// covers it.
//
// Temporary until GoWebFrameWerks router defers popstate scroll restoration:
// https://github.com/monstercameron/CashFlux/issues/295
func TryRestoreScroll() {
	if !pendingScroll.active {
		return
	}
	win := js.Global()
	if win.IsUndefined() || win.IsNull() {
		return
	}
	if locationKey() != pendingScroll.key {
		cancelPendingScroll()
		return
	}
	doc := win.Get("document")
	if doc.IsUndefined() || doc.IsNull() {
		return
	}
	el := doc.Get("documentElement")
	if el.IsUndefined() || el.IsNull() {
		return
	}
	maxY := el.Get("scrollHeight").Float() - win.Get("innerHeight").Float()
	if maxY+4 < pendingScroll.y {
		pendingScroll.tries++
		if pendingScroll.tries < maxRestoreTries {
			scheduleRestoreScroll()
		} else {
			cancelPendingScroll()
		}
		return
	}
	x, y := pendingScroll.x, pendingScroll.y
	cancelPendingScroll()
	origScrollTo.Invoke(x, y)
}
