// SPDX-License-Identifier: MIT

//go:build js && wasm

package ui

import (
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

// EmptyStateProps configures a shared EmptyState block.
type EmptyStateProps struct {
	// Icon is an optional decorative glyph shown above or beside the title.
	Icon icon.Name
	// Title is the short headline explaining why the area is empty.
	Title string
	// Body is optional supporting copy (string or rich node via BodyNode).
	Body     string
	BodyNode uic.Node
	// Action is an optional CTA button or link rendered below the copy.
	Action uic.Node
	// Compact renders the inline/card-sized empty state instead of a full panel.
	Compact bool
	// Class appends extra classes to the root element.
	Class string
	// TestID sets an optional data-testid on the root element.
	TestID string
}

// EmptyState renders a consistent, plain-English empty state across pages,
// cards, and drawers. Display-only (no hooks), safe inside any conditional.
func EmptyState(props EmptyStateProps) uic.Node {
	cls := "empty-state"
	if props.Compact {
		cls += " empty-state--compact"
	}
	if props.Class != "" {
		cls += " " + props.Class
	}
	args := []any{css.Class(cls)}
	if props.TestID != "" {
		args = append(args, Attr("data-testid", props.TestID))
	}
	if props.Icon != "" {
		args = append(args, Span(css.Class("empty-state-icon"), Attr("aria-hidden", "true"),
			Icon(props.Icon, css.Class(tw.W5, tw.H5))))
	}
	if props.Title != "" {
		args = append(args, P(css.Class("empty-state-title", tw.FontSM, tw.FontMedium), props.Title))
	}
	if props.BodyNode != nil {
		args = append(args, Div(css.Class("empty-state-body", tw.TextDim), props.BodyNode))
	} else if props.Body != "" {
		args = append(args, P(css.Class("empty-state-body", tw.TextDim), props.Body))
	}
	if props.Action != nil {
		args = append(args, Div(css.Class("empty-state-action"), props.Action))
	}
	return Div(args...)
}
