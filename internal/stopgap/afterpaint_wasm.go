// SPDX-License-Identifier: MIT

//go:build js && wasm

package stopgap

import (
	"context"
	"syscall/js"

	"github.com/monstercameron/GoWebFrameWerks/rx"
)

// AfterFirstPaint schedules fn after the browser has painted a frame, so deferred work such as
// loading trial stops never holds up the opening paint. It cancels pending callbacks and releases
// its JS functions if ctx's owner is disposed before fn runs.
//
// Temporary until GoWebFrameWerks provides a post-paint scheduler helper:
// https://github.com/monstercameron/CashFlux/issues/295
func AfterFirstPaint(ctx context.Context, fn func()) {
	if fn == nil {
		return
	}
	win := js.Global()
	if win.IsUndefined() || win.IsNull() {
		rx.AfterCommit(ctx, fn)
		return
	}
	done := false
	var rafCB, timerCB js.Func
	var rafID, timerID js.Value
	cleanup := func() {
		if done {
			return
		}
		done = true
		if !rafID.IsUndefined() && !rafID.IsNull() && win.Get("cancelAnimationFrame").Type() == js.TypeFunction {
			win.Call("cancelAnimationFrame", rafID)
		}
		if !timerID.IsUndefined() && !timerID.IsNull() && win.Get("clearTimeout").Type() == js.TypeFunction {
			win.Call("clearTimeout", timerID)
		}
		rafCB.Release()
		timerCB.Release()
	}
	timerCB = js.FuncOf(func(js.Value, []js.Value) any {
		if done {
			return nil
		}
		cleanup()
		fn()
		return nil
	})
	rafCB = js.FuncOf(func(js.Value, []js.Value) any {
		if done {
			return nil
		}
		rafID = js.Undefined()
		if win.Get("setTimeout").Type() == js.TypeFunction {
			timerID = win.Call("setTimeout", timerCB, 0)
			return nil
		}
		cleanup()
		fn()
		return nil
	})
	rx.OnCleanup(ctx, cleanup)
	if win.Get("requestAnimationFrame").Type() == js.TypeFunction {
		rafID = win.Call("requestAnimationFrame", rafCB)
		return
	}
	if win.Get("setTimeout").Type() == js.TypeFunction {
		timerID = win.Call("setTimeout", timerCB, 0)
		return
	}
	cleanup()
	fn()
}

// FocusByID focuses the element with the given DOM id if it exists. Used when a real control
// replaces a placeholder control while the user has focus on it.
//
// Temporary until GoWebFrameWerks supports preserving focus across keyed control swaps:
// https://github.com/monstercameron/CashFlux/issues/295
func FocusByID(id string) {
	doc := js.Global().Get("document")
	if doc.IsUndefined() || doc.IsNull() {
		return
	}
	el := doc.Call("getElementById", id)
	if !el.IsUndefined() && !el.IsNull() {
		el.Call("focus")
	}
}
