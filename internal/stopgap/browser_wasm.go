// SPDX-License-Identifier: MIT

//go:build js && wasm

package stopgap

import (
	"context"
	"syscall/js"

	"github.com/monstercameron/GoWebFrameWerks/web/device"
)

// JSBlob implements h.PreviewSource.
func (b blob) JSBlob() (any, bool) {
	constructor := js.Global().Get("Blob")
	if constructor.Type() != js.TypeFunction {
		return nil, false
	}
	bytes := js.Global().Get("Uint8Array").New(len(b.data))
	js.CopyBytesToJS(bytes, b.data)
	return constructor.New([]any{bytes}, map[string]any{"type": b.kind}), true
}

// Print opens the browser's print window and returns when it has closed. Two frames pass first, so
// that what changed just before is on the page.
//
// Replaced by device.Print: https://github.com/monstercameron/GoWebFrameWerks/issues/221
func Print(ctx context.Context) error {
	window := js.Global()
	if window.Get("print").Type() != js.TypeFunction || window.Get("requestAnimationFrame").Type() != js.TypeFunction {
		return device.ErrUnavailable
	}
	closed := make(chan struct{}, 1)
	after := js.FuncOf(func(js.Value, []js.Value) any {
		select {
		case closed <- struct{}{}:
		default:
		}
		return nil
	})
	defer after.Release()
	window.Call("addEventListener", "afterprint", after)
	defer window.Call("removeEventListener", "afterprint", after)

	open := js.FuncOf(func(js.Value, []js.Value) any { window.Call("print"); return nil })
	defer open.Release()
	wait := js.FuncOf(func(js.Value, []js.Value) any { window.Call("requestAnimationFrame", open); return nil })
	defer wait.Release()
	window.Call("requestAnimationFrame", wait)
	select {
	case <-closed:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
