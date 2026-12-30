// SPDX-License-Identifier: MIT

//go:build js && wasm

package browserdisk

import (
	"context"
	"syscall/js"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// Outside switches browser notifications on or off. It only asks the browser for permission when on is
// true and the person has not decided yet, never on its own.
func Outside(ctx context.Context, on bool) (settings.Permission, error) {
	n := js.Global().Get("Notification")
	if !n.Truthy() {
		return settings.PermissionNone, nil
	}
	perm := n.Get("permission")
	if perm.Type() != js.TypeString {
		return settings.PermissionNone, nil
	}
	switch perm.String() {
	case "denied":
		return settings.PermissionRefused, nil
	case "granted":
		if !on {
			return settings.PermissionOff, nil
		}
		return settings.PermissionOn, nil
	}
	if !on {
		return settings.PermissionOff, nil
	}
	if n.Get("requestPermission").Type() != js.TypeFunction {
		return settings.PermissionNone, nil
	}
	promise := n.Call("requestPermission")
	if !promise.Truthy() || promise.Get("then").Type() != js.TypeFunction {
		return settings.PermissionNone, nil
	}
	got, err := await(ctx, promise)
	if err != nil {
		return settings.PermissionOff, err
	}
	switch got.String() {
	case "granted":
		return settings.PermissionOn, nil
	case "denied":
		return settings.PermissionRefused, nil
	default:
		return settings.PermissionOff, nil
	}
}

// Notify shows one browser notification when Notification is available and permission is already
// granted. It never asks the browser for permission on its own. When constructing Notification
// directly from the page is disallowed (such as Chrome on Android), it falls back to the active
// service worker registration's showNotification.
func Notify(title, body, tag string) {
	n := js.Global().Get("Notification")
	if !n.Truthy() {
		return
	}
	perm := n.Get("permission")
	if perm.Type() != js.TypeString || perm.String() != "granted" {
		return
	}
	url := "/notifications"
	opts := map[string]any{
		"body":  body,
		"icon":  "/icon-192.png",
		"badge": "/badge-72.png",
	}
	if tag != "" {
		opts["tag"] = tag
		if tag != "cashflux:alerts" {
			url = "/notifications?open=" + js.Global().Call("encodeURIComponent", tag).String()
		}
	}
	opts["data"] = map[string]any{"url": url}
	if n.Type() == js.TypeFunction && newNotification(n, title, opts) {
		return
	}
	showServiceWorkerNotification(title, opts)
}

func newNotification(ctor js.Value, title string, opts map[string]any) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	ctor.New(title, opts)
	return true
}

func showServiceWorkerNotification(title string, opts map[string]any) {
	nav := js.Global().Get("navigator")
	if !nav.Truthy() {
		return
	}
	sw := nav.Get("serviceWorker")
	if !sw.Truthy() || sw.Get("getRegistration").Type() != js.TypeFunction {
		return
	}
	promise := sw.Call("getRegistration")
	if !promise.Truthy() || promise.Get("then").Type() != js.TypeFunction {
		return
	}
	var onReg, onErr js.Func
	onReg = js.FuncOf(func(_ js.Value, args []js.Value) any {
		defer onReg.Release()
		defer onErr.Release()
		if len(args) == 0 || !args[0].Truthy() {
			return nil
		}
		reg := args[0]
		if reg.Get("showNotification").Type() != js.TypeFunction {
			return nil
		}
		show := reg.Call("showNotification", title, opts)
		if show.Truthy() && show.Get("then").Type() == js.TypeFunction {
			var done js.Func
			done = js.FuncOf(func(js.Value, []js.Value) any {
				done.Release()
				return nil
			})
			show.Call("then", done, done)
		}
		return nil
	})
	onErr = js.FuncOf(func(js.Value, []js.Value) any {
		defer onReg.Release()
		defer onErr.Release()
		return nil
	})
	promise.Call("then", onReg, onErr)
}
