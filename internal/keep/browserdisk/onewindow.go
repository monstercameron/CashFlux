// SPDX-License-Identifier: MIT

//go:build js && wasm

package browserdisk

import (
	"context"
	"syscall/js"
)

// OneWindow runs do while no other window of this browser runs one of the same name, and returns when it is
// through. A window that closes meanwhile lets the next one go on. When the browser does not grant it, do
// does not run and there is an error. A browser that knows no locks runs it at once. Never call it from
// inside a callback of JavaScript, because it waits.
func OneWindow(ctx context.Context, name string, do func()) error {
	locks := js.Global().Get("navigator").Get("locks")
	if !locks.Truthy() || locks.Get("request").Type() != js.TypeFunction {
		do()
		return nil
	}
	// The browser holds the lock until the promise that the callback returns has settled. The callback itself
	// must not wait: nothing else would run in this window until it returns.
	var hold js.Func
	granted := js.FuncOf(func(js.Value, []js.Value) any {
		hold = js.FuncOf(func(_ js.Value, args []js.Value) any {
			go func() {
				defer args[0].Invoke()
				do()
			}()
			return nil
		})
		return js.Global().Get("Promise").New(hold)
	})
	defer func() {
		granted.Release()
		if hold.Truthy() {
			hold.Release()
		}
	}()
	// Leaving earlier would release what the browser still calls.
	_, err := await(context.WithoutCancel(ctx), locks.Call("request", name, granted))
	return err
}
