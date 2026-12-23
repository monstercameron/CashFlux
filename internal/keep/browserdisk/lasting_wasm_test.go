// SPDX-License-Identifier: MIT

//go:build js && wasm

package browserdisk_test

import (
	"syscall/js"
	"testing"

	"github.com/monstercameron/CashFlux/internal/keep/browserdisk"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

func TestLasting(t *testing.T) {
	navigator := js.Global().Get("navigator")
	defer func() { js.Global().Get("Reflect").Call("deleteProperty", navigator, "storage") }()
	for name, c := range map[string]struct {
		storage string
		ask     bool
		want    settings.Permission
		fails   bool
	}{
		"a browser that cannot":  {"undefined", true, settings.PermissionNone, false},
		"an old one":             {"({})", true, settings.PermissionNone, false},
		"it has agreed":          {"({persisted: async () => true, persist: async () => { throw Error('asked') }})", true, settings.PermissionOn, false},
		"nobody asked":           {"({persisted: async () => false, persist: async () => { throw Error('asked') }})", false, settings.PermissionOff, false},
		"it agrees":              {"({persisted: async () => false, persist: async () => true})", true, settings.PermissionOn, false},
		"it does not":            {"({persisted: async () => false, persist: async () => false})", true, settings.PermissionRefused, false},
		"it does not answer":     {"({persisted: async () => { throw Error('no') }, persist: async () => true})", true, settings.PermissionNone, true},
		"asking does not answer": {"({persisted: async () => false, persist: async () => { throw Error('no') }})", true, settings.PermissionNone, true},
	} {
		js.Global().Get("Object").Call("defineProperty", navigator, "storage", map[string]any{"configurable": true, "value": js.Global().Call("eval", c.storage)})
		got, err := browserdisk.Lasting(t.Context(), c.ask)
		if got != c.want || (err != nil) != c.fails {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
}
