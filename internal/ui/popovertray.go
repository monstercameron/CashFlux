// SPDX-License-Identifier: MIT

//go:build js && wasm

package ui

import (
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

// PopoverTrayProps configures a shared floating popover tray (.cf-tray) used
// by top-bar drawers such as the Notification tray.
type PopoverTrayProps struct {
	// Header is an optional top slot (typically ui.SectionHeader).
	Header uic.Node
	// Body is the primary scrollable content slot.
	Body uic.Node
	// Footer is an optional bottom action bar.
	Footer uic.Node
	// AriaLabel names the dialog region for assistive technology.
	AriaLabel string
	// TestID sets an optional data-testid on the dialog container.
	TestID string
	// Class appends extra class names to the tray root.
	Class string
}

// PopoverTray renders a standardized, token-styled floating dialog tray with
// optional header, scrollable body, and footer bands. It owns no hooks, so it
// is safe to mount conditionally from any trigger wrapper.
func PopoverTray(props PopoverTrayProps) uic.Node {
	clsParts := []any{"cf-tray"}
	if props.Class != "" {
		clsParts = append(clsParts, props.Class)
	}
	rootArgs := []any{
		css.Class(clsParts...),
		Attr("role", "dialog"),
	}
	if props.AriaLabel != "" {
		rootArgs = append(rootArgs, Attr("aria-label", props.AriaLabel))
	}
	if props.TestID != "" {
		rootArgs = append(rootArgs, Attr("data-testid", props.TestID))
	}
	if props.Header != nil {
		rootArgs = append(rootArgs, Div(css.Class("cf-tray-head"), props.Header))
	}
	if props.Body != nil {
		rootArgs = append(rootArgs, Div(css.Class("cf-tray-body"), props.Body))
	}
	if props.Footer != nil {
		rootArgs = append(rootArgs, Div(css.Class("cf-tray-foot"), props.Footer))
	}
	return Div(rootArgs...)
}
