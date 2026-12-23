// SPDX-License-Identifier: MIT

//go:build js && wasm

package browserdisk_test

import (
	"syscall/js"
	"testing"

	"github.com/monstercameron/CashFlux/internal/keep/browserdisk"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

func TestOutside(t *testing.T) {
	global := js.Global()
	obj := global.Get("Object")
	desc := obj.Call("getOwnPropertyDescriptor", global, "Notification")
	t.Cleanup(func() {
		if desc.Truthy() {
			obj.Call("defineProperty", global, "Notification", desc)
		} else {
			global.Get("Reflect").Call("deleteProperty", global, "Notification")
		}
	})

	for name, c := range map[string]struct {
		notification string
		on           bool
		want         settings.Permission
		fails        bool
	}{
		"a browser that cannot":         {"undefined", true, settings.PermissionNone, false},
		"an incomplete object":          {"({})", true, settings.PermissionNone, false},
		"already refused, switch on":    {"({permission: 'denied', requestPermission: () => { throw Error('asked') }})", true, settings.PermissionRefused, false},
		"already refused, switch off":   {"({permission: 'denied', requestPermission: () => { throw Error('asked') }})", false, settings.PermissionRefused, false},
		"switch off without asking":     {"({permission: 'default', requestPermission: () => { throw Error('asked') }})", false, settings.PermissionOff, false},
		"switch off when granted":       {"({permission: 'granted', requestPermission: () => { throw Error('asked') }})", false, settings.PermissionOff, false},
		"already granted without ask":   {"({permission: 'granted', requestPermission: () => { throw Error('asked') }})", true, settings.PermissionOn, false},
		"no requestPermission function": {"({permission: 'default'})", true, settings.PermissionNone, false},
		"non-promise requestPermission": {"({permission: 'default', requestPermission: () => null})", true, settings.PermissionNone, false},
		"person agrees":                 {"({permission: 'default', requestPermission: async () => 'granted'})", true, settings.PermissionOn, false},
		"person refuses":                {"({permission: 'default', requestPermission: async () => 'denied'})", true, settings.PermissionRefused, false},
		"person dismisses":              {"({permission: 'default', requestPermission: async () => 'default'})", true, settings.PermissionOff, false},
		"asking fails":                  {"({permission: 'default', requestPermission: async () => { throw Error('no') }})", true, settings.PermissionOff, true},
	} {
		global.Get("Object").Call("defineProperty", global, "Notification", map[string]any{"configurable": true, "writable": true, "value": global.Call("eval", c.notification)})
		got, err := browserdisk.Outside(t.Context(), c.on)
		if got != c.want || (err != nil) != c.fails {
			t.Errorf("%s: %q, %v (want %q, fails=%v)", name, got, err, c.want, c.fails)
		}
	}
}
