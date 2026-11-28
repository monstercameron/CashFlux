// SPDX-License-Identifier: MIT

//go:build js && wasm

package ui

import (
	"strconv"

	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

// ActionKind selects the visual emphasis of an ActionButton.
type ActionKind uint8

const (
	// ActionQuiet is the default secondary button (.btn).
	ActionQuiet ActionKind = iota
	// ActionPrimary highlights the primary call to action (.btn.btn-primary).
	ActionPrimary
	// ActionDanger marks a destructive action (.btn.btn-danger).
	ActionDanger
)

// ActionButtonProps configures a shared ActionButton.
type ActionButtonProps struct {
	Label     string
	TestID    string
	Title     string
	AriaLabel string
	Kind      ActionKind
	Disabled  bool
	Class     string
	// Expanded marks the button as a disclosure toggle: when set it is rendered
	// as aria-expanded so assistive technology announces open and closed.
	Expanded *bool
	// Controls is the id of the region the button shows or hides (aria-controls).
	Controls string
	OnClick  func()
}

// ActionButton renders an accessible button that owns its own click hook, so it
// is safe to place inside conditional slots and variable-length MapKeyed loops.
func ActionButton(props ActionButtonProps) uic.Node {
	return uic.CreateElement(actionButton, props)
}

func actionButton(props ActionButtonProps) uic.Node {
	cls := "btn"
	switch props.Kind {
	case ActionPrimary:
		cls += " btn-primary"
	case ActionDanger:
		cls += " btn-danger"
	}
	if props.Class != "" {
		cls += " " + props.Class
	}
	args := []any{
		css.Class(cls),
		Type("button"),
		DisabledIf(props.Disabled),
	}
	if props.TestID != "" {
		args = append(args, Attr("data-testid", props.TestID))
	}
	if props.Title != "" {
		args = append(args, Title(props.Title))
	}
	if props.AriaLabel != "" {
		args = append(args, Attr("aria-label", props.AriaLabel))
	}
	if props.Expanded != nil {
		args = append(args, Attr("aria-expanded", strconv.FormatBool(*props.Expanded)))
	}
	if props.Controls != "" {
		args = append(args, Attr("aria-controls", props.Controls))
	}
	onClick := props.OnClick
	disabled := props.Disabled
	args = append(args, OnClick(func() {
		if !disabled && onClick != nil {
			onClick()
		}
	}), props.Label)
	return Button(args...)
}
