// SPDX-License-Identifier: MIT

//go:build js && wasm

package ui

import (
	"strings"
	"testing"

	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
)

// Opening, filtering and closing a picker must not change its hook order or
// leave option rows without keys. The framework's Overlay adds a hook while
// open; pickerOverlay hides that by remounting.
func TestPickerOpenAndCloseKeepHookOrder(t *testing.T) {
	f := render.New(t)
	renderPickerForTest(f, PickerProps{ID: "p", Label: "P", Searchable: true, Options: groupedPickerOptions()})
	f.ByID("p").Dispatch("onkeydown", render.Event{Key: "ArrowDown"})
	f.ByID("p-search").Dispatch("oninput", render.Event{Value: "s"})
	f.ByID("p-search").Dispatch("onkeydown", render.Event{Key: "Escape"})
	f.ByID("p").Dispatch("onkeydown", render.Event{Key: "ArrowDown"})
	for _, d := range f.BuildDiagnostics() {
		message := strings.ToLower(d.Message)
		if strings.Contains(message, "hook") || strings.Contains(message, "without keys") || strings.Contains(message, "panic") {
			t.Errorf("picker diagnostic: %s %s", d.Code, d.Message)
		}
	}
}

func TestMultiPickerOpenAndCloseKeepHookOrder(t *testing.T) {
	f := render.New(t)
	renderMultiPickerForTest(f, MultiPickerProps{ID: "m", Label: "M", Options: groupedPickerOptions()})
	f.ByID("m").Dispatch("onclick", render.Event{})
	for _, d := range f.BuildDiagnostics() {
		if strings.Contains(strings.ToLower(d.Message), "hook") {
			t.Errorf("multi picker diagnostic: %s %s", d.Code, d.Message)
		}
	}
}
