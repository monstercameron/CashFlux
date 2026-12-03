// SPDX-License-Identifier: MIT

//go:build js && wasm

// This file uses a qualified import for html/shorthand (alias "sh") rather than
// the usual dot-import because our exported symbols — SelectOption, SelectInput —
// otherwise clash with shorthand's Option() and Select() element functions.

package ui

import (
	sh "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

// SelectOption and OptionsFrom are defined in select_pure.go (no build tag) so
// they can be unit-tested on native Go without a browser/wasm runtime.

// ---------------------------------------------------------------------------
// SelectInput
// ---------------------------------------------------------------------------

// SelectInputProps configures a SelectInput control.
type SelectInputProps struct {
	// Options is the list of choices. Build with OptionsFrom or inline literals.
	Options []SelectOption
	// Selected is the currently-selected option value.
	Selected string
	// OnChange is called with the new value when the user picks an option.
	// May be nil (the select renders but does nothing on change).
	OnChange func(value string)
	// OnChangeHandler is an optional pre-created uic.Handler for callers that
	// already own a stable UseEvent handler. Takes precedence over OnChange.
	OnChangeHandler uic.Handler
	// AriaLabel is the accessible name. Required when the select has no associated
	// <label> element (passed as aria-label). WCAG 1.3.1 / 4.1.2.
	AriaLabel string
	// Class is extra CSS classes appended to the base "field" class.
	Class string
	// TestID is an optional data-testid attribute for e2e selectors.
	TestID string
	// ID is the element id of the select, so a Field label can name it in its for attribute.
	// Empty adds none.
	ID string
	// SyncValue also sets the select's value property to Selected. Set it when the select has to
	// follow Selected after the reader has picked an option, because the per-option selected
	// attribute alone does not change what a picked select shows.
	SyncValue bool
	// Disabled disables the select control.
	Disabled bool
	// Title sets an optional tooltip attribute.
	Title string
	// Extra carries any additional element options.
	Extra []any
}

// SelectInput renders a native <select> element from a typed option list. It
// consolidates the 103× hand-rolled Option-loop pattern found across screens:
// callers supply SelectInputProps (built with OptionsFrom or inline literals)
// instead of repeating the SelectedIf loop themselves.
//
// SelectInput is its own component (wrapped in uic.CreateElement) so its
// OnChange hook stays at a stable render position — safe to call inside rows
// that are themselves inside variable-length lists.
func SelectInput(props SelectInputProps) uic.Node {
	if props.OnChange == nil && props.OnChangeHandler != (uic.Handler{}) {
		return uic.CreateElement(selectInputHandlerWidget, props)
	}
	return uic.CreateElement(selectInputWidget, props)
}

func selectInputCommonArgs(props SelectInputProps) []any {
	cls := "field"
	if props.Class != "" {
		cls += " " + props.Class
	}
	args := []any{sh.ClassStr(cls)}
	if props.AriaLabel != "" {
		args = append(args, sh.Attr("aria-label", props.AriaLabel))
	}
	if props.Title != "" {
		args = append(args, sh.Title(props.Title))
	}
	if props.ID != "" {
		args = append(args, sh.Attr("id", props.ID))
	}
	if props.TestID != "" {
		args = append(args, sh.Attr("data-testid", props.TestID))
	}
	if props.Disabled {
		args = append(args, sh.DisabledIf(true))
	}
	return args
}

func selectInputFinish(props SelectInputProps, args []any) uic.Node {
	if props.SyncValue {
		args = append(args, sh.Value(props.Selected))
	}
	args = append(args, props.Extra...)
	for _, o := range props.Options {
		args = append(args, sh.Option(sh.Value(o.Value), sh.SelectedIf(props.Selected == o.Value), o.Label))
	}
	return sh.Select(args...)
}

func selectInputWidget(props SelectInputProps) uic.Node {
	onChange := props.OnChange
	args := selectInputCommonArgs(props)
	args = append(args, sh.OnChange(func(e uic.Event) {
		if onChange != nil {
			onChange(e.GetValue())
		}
	}))
	return selectInputFinish(props, args)
}

func selectInputHandlerWidget(props SelectInputProps) uic.Node {
	args := selectInputCommonArgs(props)
	args = append(args, sh.OnChange(props.OnChangeHandler))
	return selectInputFinish(props, args)
}
