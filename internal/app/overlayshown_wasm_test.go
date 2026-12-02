// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"syscall/js"
	"testing"
)

// A hidden overlay that still says aria-modal="true" locks scrolling on every
// page until a reload.
func TestHiddenOverlayStopsClaimingToBeModal(t *testing.T) {
	element := js.Global().Get("Function").New(`const attrs = {}; return {
		style: {},
		setAttribute: (name, value) => { attrs[name] = value; },
		getAttribute: (name) => attrs[name] ?? null,
	};`)
	overlay, dialog := element.Invoke(), element.Invoke()
	for _, step := range []struct {
		shown          bool
		display, modal string
	}{
		{true, "grid", "true"},
		{false, "none", "false"},
		{true, "grid", "true"},
	} {
		setOverlayShown(overlay, dialog, step.shown)
		if got := overlay.Get("style").Get("display").String(); got != step.display {
			t.Fatalf("shown=%v: display = %q, want %q", step.shown, got, step.display)
		}
		if got := dialog.Call("getAttribute", "aria-modal").String(); got != step.modal {
			t.Fatalf("shown=%v: aria-modal = %q, want %q", step.shown, got, step.modal)
		}
	}
}

func TestUnlockGateClearsAriaModalAndRestoresRoot(t *testing.T) {
	makeEl := js.Global().Get("Function").New(`const attrs = {}; return {
		style: {},
		inert: true,
		setAttribute: (name, value) => { attrs[name] = value; },
		getAttribute: (name) => attrs[name] ?? null,
	};`)
	gate, root := makeEl.Invoke(), makeEl.Invoke()
	gate.Call("setAttribute", "role", "dialog")
	gate.Call("setAttribute", "aria-modal", "true")
	gate.Get("style").Set("display", "grid")
	doc := js.Global().Get("Function").New("root", `return { getElementById: (id) => id === "app" ? root : null };`).Invoke(root)

	unlockGate(doc, gate)

	if got := gate.Get("style").Get("display").String(); got != "none" {
		t.Fatalf("gate display = %q, want none", got)
	}
	if got := gate.Call("getAttribute", "aria-modal").String(); got != "false" {
		t.Fatalf("gate aria-modal = %q, want false (stale aria-modal=true locks page scroll)", got)
	}
	if root.Get("inert").Bool() {
		t.Fatal("app root remained inert after unlockGate")
	}
}
