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

// SectionHeaderProps configures a standardized card or page section header.
type SectionHeaderProps struct {
	// Title is the primary heading text.
	Title string
	// Subtitle is an optional quiet description displayed directly under Title.
	Subtitle string
	// HeadingLevel selects <h2> (default), <h3>, or <h4>.
	HeadingLevel int
	// Icon is an optional decorative icon beside the title.
	Icon icon.Name
	// Badge is an optional inline pill or counter rendered beside the title.
	Badge uic.Node
	// Actions holds optional right-aligned buttons or controls.
	Actions uic.Node
	// ID sets an optional element id on the heading container.
	ID string
	// TestID sets an optional data-testid on the header root.
	TestID string
	// Class appends extra classes to the header root.
	Class string
}

// SectionHeader renders a clean, token-styled section header with semantic
// heading hierarchy, optional icon and badge pill, quiet subtitle, and
// right-aligned action slot. It owns no hooks and is safe in any render path.
func SectionHeader(props SectionHeaderProps) uic.Node {
	titleContent := []any{css.Class("cf-section-head-title")}
	if props.Icon != "" {
		titleContent = append(titleContent, Icon(props.Icon, css.Class("cf-section-head-icon", tw.W4, tw.H4)))
	}
	titleContent = append(titleContent, props.Title)

	var heading uic.Node
	switch ClampHeadingLevel(props.HeadingLevel) {
	case 3:
		heading = H3(titleContent...)
	case 4:
		heading = H4(titleContent...)
	default:
		heading = H2(titleContent...)
	}

	titleRowArgs := []any{css.Class("cf-section-head-title-row"), heading}
	if props.Badge != nil {
		titleRowArgs = append(titleRowArgs, props.Badge)
	}

	mainArgs := []any{css.Class("cf-section-head-main"), Div(titleRowArgs...)}
	if props.Subtitle != "" {
		mainArgs = append(mainArgs, P(css.Class("cf-section-head-sub"), props.Subtitle))
	}

	clsParts := []any{"cf-section-head"}
	if props.Class != "" {
		clsParts = append(clsParts, props.Class)
	}
	rootArgs := []any{css.Class(clsParts...)}
	if props.ID != "" {
		rootArgs = append(rootArgs, Attr("id", props.ID))
	}
	if props.TestID != "" {
		rootArgs = append(rootArgs, Attr("data-testid", props.TestID))
	}
	rootArgs = append(rootArgs, Div(mainArgs...))
	if props.Actions != nil {
		rootArgs = append(rootArgs, Div(css.Class("cf-section-head-actions"), props.Actions))
	}
	return Div(rootArgs...)
}
