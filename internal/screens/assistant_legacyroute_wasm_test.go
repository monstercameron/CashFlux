// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"syscall/js"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// An Assistant URL without a tab segment, opened cold (the hub not mounted yet),
// must move the address bar to the tab's canonical path by replacing the history
// entry. A pushed navigation re-renders while mount effects are still waiting to
// run, and it leaves behind an entry that Back can only bounce off.
func TestAssistantRoutesCanonicalizeOnFirstVisit(t *testing.T) {
	for _, tc := range []struct{ path, want string }{
		{"/assistant", "/assistant/ask"},
		{"/insights", "/assistant/insights"},
		{"/smart", "/assistant/automations"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			global := js.Global()
			location := global.Get("Object").New()
			location.Set("pathname", tc.path)
			history := global.Get("Object").New()
			replace := js.FuncOf(func(_ js.Value, args []js.Value) any {
				location.Set("pathname", args[2].String())
				return nil
			})
			history.Set("replaceState", replace)
			var pushes int
			push := js.FuncOf(func(_ js.Value, _ []js.Value) any {
				pushes++
				return nil
			})
			history.Set("pushState", push)
			previous := map[string]js.Value{}
			for name, value := range map[string]any{
				"location":      location,
				"history":       history,
				"dispatchEvent": global.Get("Function").New("return true"),
				"PopStateEvent": global.Get("Function").New("type", "this.type = type"),
			} {
				previous[name] = global.Get(name)
				global.Set(name, value)
			}
			if window := global.Get("window"); !window.Truthy() {
				previous["window"] = window
				global.Set("window", global.Get("Object").New())
			}
			defer func() {
				for name, value := range previous {
					global.Set(name, value)
				}
				replace.Release()
				push.Release()
			}()

			var view func() ui.Node
			for _, route := range All() {
				if route.Path == tc.path {
					view = route.View
				}
			}
			if view == nil {
				t.Fatalf("no screen registered at %s", tc.path)
			}
			// The cold case: the tab atom still holds its default.
			assistantTabCaptured = false
			f := render.New(t)
			defer f.Cleanup()
			f.Render(ui.CreateElement(func() ui.Node {
				uistate.UseAssistantTab().Get()
				return view()
			}))
			deadline := time.Now().Add(2 * time.Second)
			for location.Get("pathname").String() != tc.want && time.Now().Before(deadline) {
				f.Stabilize()
				time.Sleep(10 * time.Millisecond)
			}
			if got := location.Get("pathname").String(); got != tc.want {
				t.Fatalf("path = %q, want %q", got, tc.want)
			}
			if pushes != 0 {
				t.Fatalf("redirect pushed %d history entries, want a replaced entry", pushes)
			}
		})
	}
}
