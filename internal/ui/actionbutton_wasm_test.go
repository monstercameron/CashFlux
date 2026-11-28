// SPDX-License-Identifier: MIT

//go:build js && wasm

package ui

import (
	"testing"

	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
)

func TestActionButtonEmitsClickAndRespectsDisabled(t *testing.T) {
	t.Run("enabled primary", func(t *testing.T) {
		clicks := 0
		f := render.New(t)
		defer f.Cleanup()
		f.Render(ActionButton(ActionButtonProps{
			Label:   "Back up everything",
			TestID:  "act-btn",
			Kind:    ActionPrimary,
			OnClick: func() { clicks++ },
		}))
		btn := buttonByTestID(f, "act-btn")
		if btn == nil || !containsClass(btn.Attr("class"), "btn-primary") {
			t.Fatal("primary ActionButton missing btn-primary class")
		}
		btn.Click()
		f.Stabilize()
		if clicks != 1 {
			t.Fatalf("clicks = %d, want 1", clicks)
		}
	})

	t.Run("disabled danger", func(t *testing.T) {
		clicks := 0
		f := render.New(t)
		defer f.Cleanup()
		f.Render(ActionButton(ActionButtonProps{
			Label:    "Wipe data",
			TestID:   "act-danger",
			Kind:     ActionDanger,
			Disabled: true,
			OnClick:  func() { clicks++ },
		}))
		btn := buttonByTestID(f, "act-danger")
		if btn == nil || !containsClass(btn.Attr("class"), "btn-danger") {
			t.Fatal("danger ActionButton missing btn-danger class")
		}
		btn.Click()
		f.Stabilize()
		if clicks != 0 {
			t.Fatalf("disabled button fired %d clicks", clicks)
		}
	})
}

func TestActionButtonDisclosureAttributes(t *testing.T) {
	f := render.New(t)
	defer f.Cleanup()
	open := true
	f.Render(ActionButton(ActionButtonProps{
		Label: "Settings", TestID: "act-toggle", Expanded: &open, Controls: "drawer",
	}))
	btn := buttonByTestID(f, "act-toggle")
	if btn == nil || btn.Attr("aria-expanded") != "true" || btn.Attr("aria-controls") != "drawer" {
		t.Fatalf("disclosure button lost its expanded state or target: %#v", btn)
	}
}
