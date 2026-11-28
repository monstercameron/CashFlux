// SPDX-License-Identifier: MIT

//go:build js && wasm

package ui

import (
	"strings"

	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

// TabStripProps configures a reusable horizontal tab bar with a sliding,
// token-styled active highlighter (.cf-tab-strip).
type TabStripProps struct {
	Label    string
	Selected string
	Options  []SegOption
	OnSelect func(string)
	// Class appends extra space-separated classes to the outer strip container.
	Class string
	// ClassParts appends typed css.Class / tw.* rules to the outer strip container.
	ClassParts []any
	TestID     string
}

// TabStrip renders a reusable, token-driven sliding tab bar backed by
// Segmented. Keep the TabStrip mounted across tab switches (keying only the
// TabPanel below) so the active highlighter glides smoothly from tab to tab.
func TabStrip(props TabStripProps) uic.Node {
	clsParts := []any{"cf-tab-strip"}
	if extra := strings.TrimSpace(props.Class); extra != "" {
		clsParts = append(clsParts, extra)
	}
	clsParts = append(clsParts, props.ClassParts...)
	args := []any{css.Class(clsParts...)}
	if props.TestID != "" {
		args = append(args, Attr("data-testid", props.TestID))
	}
	args = append(args, Segmented(SegmentedProps{
		Label:    props.Label,
		Selected: props.Selected,
		Options:  props.Options,
		OnSelect: props.OnSelect,
		RoleTabs: true,
	}))
	return Div(args...)
}

// TabPanelProps configures a reusable transitioning tab content panel.
type TabPanelProps struct {
	// Class is typically produced by TabPanelClass (or includes custom classes).
	// If empty, defaults to "cf-tab-panel is-enter-fade".
	Class  string
	TestID string
	// Tab is recorded as data-tab (and optional ExtraAttrs can add domain attrs).
	Tab   string
	Attrs []any
	Body  uic.Node
}

// TabPanel renders a tab content panel styled with the shared directional
// enter transition tokens (.cf-tab-panel). Mount under a per-tab WithKey so
// switching tabs cleanly replays the entrance animation without affecting the
// TabStrip above.
func TabPanel(props TabPanelProps) uic.Node {
	cls := strings.TrimSpace(props.Class)
	if cls == "" {
		cls = "cf-tab-panel is-enter-fade"
	} else if !strings.Contains(" "+cls+" ", " cf-tab-panel ") {
		cls = "cf-tab-panel " + cls
	}
	args := []any{css.Class(cls)}
	if props.TestID != "" {
		args = append(args, Attr("data-testid", props.TestID))
	}
	if props.Tab != "" {
		args = append(args, Attr("data-tab", props.Tab))
	}
	args = append(args, props.Attrs...)
	args = append(args, props.Body)
	return Div(args...)
}
