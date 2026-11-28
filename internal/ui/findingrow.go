// SPDX-License-Identifier: MIT

//go:build js && wasm

package ui

import (
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

// FindingRowProps configures a shared severity-coded finding or alert row.
type FindingRowProps struct {
	// Severity determines the left rail and indicator color (info/nudge/warn/alert).
	Severity FindingSeverity
	// Title is the primary finding headline.
	Title string
	// Amount is an optional right-aligned tabular figure (e.g. "$220.00").
	Amount string
	// Detail is an optional plain-English explanation below the headline.
	Detail string
	// Meta holds optional inline pills/badges (e.g. confidence or page tags).
	Meta []uic.Node
	// Actions holds optional interactive buttons (prefer ui.ActionButton).
	Actions uic.Node
	// Compact tightens padding for side rails and drawers.
	Compact bool
	// TestID sets an optional data-testid on the <article>.
	TestID string
	// Class appends extra classes to the <article>.
	Class string
	// Attrs appends optional extra attributes to the <article>.
	Attrs []any
}

// FindingRow renders a reusable, token-styled finding row with a semantic
// severity border, indicator dot, headline + tabular amount, plain-English
// detail, metadata pills, and action bar. It owns no hooks, so it is safe
// inside variable-length MapKeyed loops.
func FindingRow(props FindingRowProps) uic.Node {
	sev := NormalizeFindingSeverity(string(props.Severity))
	clsParts := []any{"cf-finding", FindingSeverityClass(sev)}
	if props.Compact {
		clsParts = append(clsParts, "is-compact")
	}
	if props.Class != "" {
		clsParts = append(clsParts, props.Class)
	}

	headArgs := []any{
		css.Class("cf-finding-head"),
		Div(css.Class("cf-finding-lead"),
			Span(css.Class("cf-finding-dot"), Attr("aria-hidden", "true")),
			Span(css.Class("cf-finding-title"), props.Title),
		),
	}
	if props.Amount != "" {
		headArgs = append(headArgs, Span(css.Class("cf-finding-amount", FindingAmountClass(sev)), props.Amount))
	}

	rootArgs := []any{
		css.Class(clsParts...),
		Attr("data-severity", string(sev)),
	}
	if props.TestID != "" {
		rootArgs = append(rootArgs, Attr("data-testid", props.TestID))
	}
	rootArgs = append(rootArgs, props.Attrs...)
	rootArgs = append(rootArgs, Div(headArgs...))
	if props.Detail != "" {
		rootArgs = append(rootArgs, P(css.Class("cf-finding-detail"), props.Detail))
	}
	if len(props.Meta) > 0 {
		metaArgs := []any{css.Class("cf-finding-meta")}
		for _, m := range props.Meta {
			if m != nil {
				metaArgs = append(metaArgs, m)
			}
		}
		if len(metaArgs) > 1 {
			rootArgs = append(rootArgs, Div(metaArgs...))
		}
	}
	if props.Actions != nil {
		rootArgs = append(rootArgs, Div(css.Class("cf-finding-actions"), props.Actions))
	}
	return Article(rootArgs...)
}
