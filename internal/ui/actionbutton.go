// SPDX-License-Identifier: MIT

//go:build js && wasm

package ui

import (
	"strconv"

	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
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
	// ActionTool renders the standard toolbar button (.btn.btn-tool).
	ActionTool
	// ActionGhost renders a borderless subtle button (.btn.btn-ghost).
	ActionGhost
	// ActionDelete renders a compact icon-delete button (.btn-del).
	ActionDelete
)

// ActionButtonProps configures a shared ActionButton.
// One prop-driven button primitive covers quiet, primary, danger, ghost, tool,
// icon-only, delete, and link-styled buttons — all hook-safe inside loops.
type ActionButtonProps struct {
	Label     string
	Icon      icon.Name
	Badge     string
	TestID    string
	Title     string
	AriaLabel string
	Kind      ActionKind
	Active    bool
	Open      bool
	Disabled  bool
	Submit    bool
	Form      string
	Href      string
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
	case ActionTool:
		cls += " btn-tool"
	case ActionGhost:
		cls += " btn-ghost"
	case ActionDelete:
		cls = "btn-del"
	}
	if props.Kind == ActionTool && props.Label == "" && props.Badge == "" {
		cls += " is-icon-only"
	}
	if props.Active {
		cls += " active"
	}
	if props.Open {
		cls += " is-open"
	}
	if props.Class != "" {
		cls += " " + props.Class
	}
	args := []any{
		css.Class(cls),
	}
	if props.Href == "" {
		btnType := "button"
		if props.Submit {
			btnType = "submit"
		}
		args = append(args, Type(btnType), DisabledIf(props.Disabled))
		if props.Form != "" {
			args = append(args, Attr("form", props.Form))
		}
	}
	if props.TestID != "" {
		args = append(args, Attr("data-testid", props.TestID))
	}
	if props.Title != "" {
		args = append(args, Title(props.Title))
	}
	ariaLabel := props.AriaLabel
	if ariaLabel == "" && props.Label == "" && props.Title != "" {
		ariaLabel = props.Title
	}
	if ariaLabel != "" {
		args = append(args, Attr("aria-label", ariaLabel))
	}
	if props.Expanded != nil {
		args = append(args, Attr("aria-expanded", strconv.FormatBool(*props.Expanded)))
	}
	if props.Controls != "" {
		args = append(args, Attr("aria-controls", props.Controls))
	}
	onClick := props.OnClick
	disabled := props.Disabled
	// Register OnClick unconditionally so hook order stays stable across Href/OnClick prop changes.
	clickOpt := OnClick(func() {
		if !disabled && onClick != nil {
			onClick()
		}
	})
	if props.Href != "" {
		args = append(args, Href(props.Href))
	}
	if onClick != nil || props.Href == "" {
		args = append(args, clickOpt)
	}
	if props.Icon != "" {
		args = append(args, Icon(props.Icon, css.Class(tw.ShrinkO, tw.W4, tw.H4)))
	}
	if props.Label != "" {
		if props.Icon != "" || props.Badge != "" {
			args = append(args, Span(props.Label))
		} else {
			args = append(args, props.Label)
		}
	}
	if props.Badge != "" {
		args = append(args, Span(css.Class("filter-badge"), Attr("aria-hidden", "true"), props.Badge))
	}
	if props.Href != "" {
		return A(args...)
	}
	return Button(args...)
}
