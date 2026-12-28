// SPDX-License-Identifier: MIT

//go:build js && wasm

package stopgap

import (
	"context"
	"syscall/js"
	"time"
)

// longestPaint is how long Painted waits at most. A hidden window paints nothing at all.
const longestPaint = 100 * time.Millisecond

// Painted returns once the browser has painted what changed until now, such as the pressed look of a button
// or a drawer that opened. scheduler.Yield does not promise that: it lets the browser paint and goes on
// also when it did not. Do not call it in an event handler.
//
// Temporary until GoWebFrameWerks provides a post-paint scheduler helper, like AfterFirstPaint:
// https://github.com/monstercameron/CashFlux/issues/295
func Painted(ctx context.Context) error {
	win := js.Global()
	if win.Get("requestAnimationFrame").Type() != js.TypeFunction || win.Get("setTimeout").Type() != js.TypeFunction {
		return ctx.Err()
	}
	done := make(chan struct{})
	var frame, after js.Func
	var timer js.Value
	after = js.FuncOf(func(js.Value, []js.Value) any {
		close(done)
		return nil
	})
	frame = js.FuncOf(func(js.Value, []js.Value) any {
		timer = win.Call("setTimeout", after, 0) // the frame is painted between the two
		return nil
	})
	id := win.Call("requestAnimationFrame", frame)
	defer func() { frame.Release(); after.Release() }()
	late := time.NewTimer(longestPaint)
	defer late.Stop()
	select {
	case <-done:
		return ctx.Err()
	case <-ctx.Done():
	case <-late.C:
	}
	win.Call("cancelAnimationFrame", id)
	// The timeout may still come when the frame was there already, however long the page is busy.
	if !timer.IsUndefined() {
		win.Call("clearTimeout", timer)
	}
	return ctx.Err()
}
