// SPDX-License-Identifier: MIT

//go:build js && wasm

package ui

import (
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

// PipelineNode tones. Empty or unknown tones render neutrally.
const (
	PipelineNeutral  = ""
	PipelinePositive = "ok"
	PipelineWarn     = "warn"
	PipelineDanger   = "danger"
	PipelineAccent   = "accent"
)

// PipelineNode describes one stage in a horizontal status Pipeline.
type PipelineNode struct {
	// Label is the small uppercase stage kicker (e.g. "This device", "Protection", "Server").
	Label string
	// Value is the primary human-readable state for this stage.
	Value string
	// Detail is an optional supporting line under Value.
	Detail string
	// Tone optionally highlights this stage's indicator ("ok", "warn", "danger", "accent").
	Tone string
	// TestID is an optional data-testid on the stage container.
	TestID string
}

// PipelineProps configures a Pipeline status strip.
type PipelineProps struct {
	// Nodes are rendered left to right with a subtle connector between adjacent nodes.
	Nodes []PipelineNode
	// Connector is the visual glyph between nodes. Defaults to "⇄".
	Connector string
	// AriaLabel gives the pipeline list an accessible label.
	AriaLabel string
	// TestID is an optional data-testid on the root container.
	TestID string
	// Class adds optional extra classes to the root container.
	Class string
}

// Pipeline renders a compact horizontal flow of connected status stages (for
// example: This device ⇄ Protection ⇄ Server). It owns no hooks and collapses
// cleanly to a vertical stack on narrow panes.
func Pipeline(props PipelineProps) uic.Node {
	if len(props.Nodes) == 0 {
		return Fragment()
	}
	connector := props.Connector
	if connector == "" {
		connector = "⇄"
	}
	classParts := []any{"pipeline"}
	if props.Class != "" {
		classParts = append(classParts, props.Class)
	}
	rootArgs := []any{css.Class(classParts...)}
	if props.AriaLabel != "" {
		rootArgs = append(rootArgs, Attr("role", "group"), Attr("aria-label", props.AriaLabel))
	}
	if props.TestID != "" {
		rootArgs = append(rootArgs, Attr("data-testid", props.TestID))
	}
	for i, node := range props.Nodes {
		if i > 0 {
			rootArgs = append(rootArgs, Span(css.Class("pipeline-arrow"), Attr("aria-hidden", "true"), connector))
		}
		nodeClasses := []any{"pipeline-node"}
		if tone := pipelineTone(node.Tone); tone != "" {
			nodeClasses = append(nodeClasses, "pipeline-node-"+tone)
		}
		nodeArgs := []any{css.Class(nodeClasses...)}
		if node.TestID != "" {
			nodeArgs = append(nodeArgs, Attr("data-testid", node.TestID))
		}
		nodeArgs = append(nodeArgs,
			Div(css.Class("pipeline-kicker"),
				Span(css.Class("pipeline-dot"), Attr("aria-hidden", "true")),
				Span(node.Label),
			),
			Div(css.Class("pipeline-value"), node.Value),
		)
		if node.Detail != "" {
			nodeArgs = append(nodeArgs, Div(css.Class("pipeline-detail"), node.Detail))
		}
		rootArgs = append(rootArgs, Div(nodeArgs...))
	}
	return Div(rootArgs...)
}

func pipelineTone(tone string) string {
	switch tone {
	case PipelinePositive, PipelineWarn, PipelineDanger, PipelineAccent:
		return tone
	default:
		return PipelineNeutral
	}
}
