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
// granted. It never asks the browser for permission on its own.
func Notify(title, body, tag string) {
	n := js.Global().Get("Notification")
	if !n.Truthy() || n.Type() != js.TypeFunction {
		return
	}
	perm := n.Get("permission")
	if perm.Type() != js.TypeString || perm.String() != "granted" {
		return
	}
	opts := map[string]any{"body": body}
	if tag != "" {
		opts["tag"] = tag
	}
	newNotification(n, title, opts)
}

func newNotification(ctor js.Value, title string, opts map[string]any) {
	defer func() { _ = recover() }()
	ctor.New(title, opts)
}
