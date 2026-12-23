// SPDX-License-Identifier: MIT

//go:build js && wasm

package browserdisk

import (
	"context"
	"errors"
	"syscall/js"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// Lasting says whether the browser keeps what CashFlux stores when the device runs low on space. With ask it
// is asked to. Some browsers then ask the person, and others decide by themselves.
func Lasting(ctx context.Context, ask bool) (settings.Permission, error) {
	storage := js.Global().Get("navigator").Get("storage")
	if !storage.Truthy() || storage.Get("persisted").Type() != js.TypeFunction || storage.Get("persist").Type() != js.TypeFunction {
		return settings.PermissionNone, nil
	}
	agreed, err := await(ctx, storage.Call("persisted"))
	if err != nil {
		return settings.PermissionNone, err
	}
	if agreed.Truthy() {
		return settings.PermissionOn, nil
	}
	if !ask {
		return settings.PermissionOff, nil
	}
	if agreed, err = await(ctx, storage.Call("persist")); err != nil {
		return settings.PermissionNone, err
	}
	if agreed.Truthy() {
		return settings.PermissionOn, nil
	}
	return settings.PermissionRefused, nil
}

// await returns what a promise comes to.
func await(ctx context.Context, promise js.Value) (js.Value, error) {
	type outcome struct {
		value js.Value
		err   error
	}
	done := make(chan outcome, 1)
	var kept, failed js.Func
	kept = js.FuncOf(func(_ js.Value, args []js.Value) any {
		defer kept.Release()
		defer failed.Release()
		done <- outcome{value: args[0]}
		return nil
	})
	failed = js.FuncOf(func(_ js.Value, args []js.Value) any {
		defer kept.Release()
		defer failed.Release()
		done <- outcome{err: errors.New("browserdisk: " + js.Global().Get("String").Invoke(args[0]).String())}
		return nil
	})
	promise.Call("then", kept, failed)
	select {
	case got := <-done:
		return got.value, got.err
	case <-ctx.Done():
		return js.Undefined(), ctx.Err()
	}
}
