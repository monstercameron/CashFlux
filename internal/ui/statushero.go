// SPDX-License-Identifier: MIT

//go:build js && wasm

package ui

import (
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

// StatusHero tones. Empty or unknown tones fall back to StatusHeroNeutral.
const (
	StatusHeroNeutral  = "neutral"
	StatusHeroAccent   = "accent"
	StatusHeroPositive = "positive"
	StatusHeroWarn     = "warn"
	StatusHeroDanger   = "danger"
)

// StatusHeroProps configures a StatusHero summary card.
type StatusHeroProps struct {
	// Tone colors the left accent bar and status indicator dot.
	Tone string
	// Title is rendered as the card's primary <h2> heading.
	Title string
	// Subtitle explains the current state in one plain-English line.
	Subtitle string
	// Pills are optional inline badges rendered beside the title (e.g. encryption or pending count).
	Pills []uic.Node
	// Meta holds optional quiet lines rendered below the subtitle inside the live status block.
	Meta []uic.Node
	// Action is an optional primary CTA rendered on the right of the header.
	Action uic.Node
	// Notice is an optional inline callout or error detail placed directly under the header.
	Notice uic.Node
	// Footer is an optional lower band such as a Pipeline strip or device caption.
	Footer uic.Node
	// TestID is the data-testid of the root <section>.
	TestID string
	// Class adds extra class names to the root <section>.
	Class string
}

// StatusHero renders a prominent, tone-coded status card with a polite ARIA
// live status block, an optional right-aligned action, an inline notice band,
// and an optional footer band. It owns no hooks, so it is safe anywhere.
func StatusHero(props StatusHeroProps) uic.Node {
	tone := statusHeroTone(props.Tone)
	classParts := []any{"card", "status-hero", "status-hero-" + tone}
	if props.Class != "" {
		classParts = append(classParts, props.Class)
	}
	headingArgs := []any{
		css.Class("status-hero-heading"),
		Span(css.Class("status-hero-dot"), Attr("aria-hidden", "true")),
		H2(css.Class("status-hero-title"), props.Title),
	}
	if len(props.Pills) > 0 {
		pillArgs := []any{css.Class("status-hero-pills")}
		for _, pill := range props.Pills {
			if pill != nil {
				pillArgs = append(pillArgs, pill)
			}
		}
		if len(pillArgs) > 1 {
			headingArgs = append(headingArgs, Div(pillArgs...))
		}
	}

	statusArgs := []any{
		css.Class("status-hero-main"),
		Attr("role", "status"),
		Attr("aria-live", "polite"),
		Attr("aria-atomic", "true"),
		Div(headingArgs...),
	}
	if props.Subtitle != "" {
		statusArgs = append(statusArgs, P(css.Class("status-hero-subtitle"), props.Subtitle))
	}
	for _, m := range props.Meta {
		if m != nil {
			statusArgs = append(statusArgs, m)
		}
	}

	topArgs := []any{css.Class("status-hero-top"), Div(statusArgs...)}
	if props.Action != nil {
		topArgs = append(topArgs, Div(css.Class("status-hero-action"), props.Action))
	}

	rootArgs := []any{css.Class(classParts...)}
	if props.TestID != "" {
		rootArgs = append(rootArgs, Attr("data-testid", props.TestID))
	}
	rootArgs = append(rootArgs, Div(topArgs...))
	if props.Notice != nil {
		rootArgs = append(rootArgs, Div(css.Class("status-hero-notice"), props.Notice))
	}
	if props.Footer != nil {
		rootArgs = append(rootArgs, Div(css.Class("status-hero-footer"), props.Footer))
	}
	return Section(rootArgs...)
}

func statusHeroTone(tone string) string {
	switch tone {
	case StatusHeroAccent, StatusHeroPositive, StatusHeroWarn, StatusHeroDanger:
		return tone
	default:
		return StatusHeroNeutral
	}
}
