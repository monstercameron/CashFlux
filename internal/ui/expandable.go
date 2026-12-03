// SPDX-License-Identifier: MIT

//go:build js && wasm

package ui

import (
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

// ExpandableListProps configures a reusable preview-capped list that keeps
// summary cards compact while letting users expand the full list in place.
type ExpandableListProps struct {
	Items []uic.Node
	// Limit is the maximum number of items rendered while collapsed.
	Limit int
	// ShowMoreLabel names the collapsed toggle for the number of hidden items
	// (e.g. "Show 3 more"). A nil func falls back to plain English.
	ShowMoreLabel func(hidden int) string
	// ShowLessLabel is the button text while expanded (e.g. "Show less").
	ShowLessLabel string
	// ListClass sets the CSS class on the items container (defaults to "insight-list").
	ListClass string
	// TestID sets an optional data-testid on the toggle button.
	TestID string
}

// ExpandableList renders at most Limit items with a calm Show more / Show less
// ActionButton footer so summary cards never bloat into unbounded walls.
func ExpandableList(props ExpandableListProps) uic.Node {
	return uic.CreateElement(expandableList, props)
}

func expandableList(props ExpandableListProps) uic.Node {
	expanded := uic.UseState(false)
	shown, hidden, canToggle := ExpandableWindow(len(props.Items), props.Limit, expanded.Get())
	listCls := props.ListClass
	if listCls == "" {
		listCls = "insight-list"
	}
	visible := props.Items
	if shown < len(visible) {
		visible = visible[:shown]
	}

	var footer uic.Node = Fragment()
	if canToggle {
		label := props.ShowLessLabel
		if label == "" {
			label = uistate.T("ui.showLess")
		}
		if !expanded.Get() {
			if props.ShowMoreLabel != nil {
				label = props.ShowMoreLabel(hidden)
			} else {
				label = uistate.T("ui.showMoreCount", hidden)
			}
		}
		footer = Div(css.Class("cf-expand-foot"),
			ActionButton(ActionButtonProps{
				Label:   label,
				TestID:  props.TestID,
				Kind:    ActionQuiet,
				Class:   "btn-sm btn-ghost",
				OnClick: func() { expanded.Set(!expanded.Get()) },
			}),
		)
	}

	return Div(css.Class("cf-expand-wrap"),
		Div(css.Class(listCls), visible),
		footer,
	)
}
