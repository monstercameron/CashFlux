// SPDX-License-Identifier: MIT

//go:build js && wasm

package ui

import (
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

// ProgressBarProps configures a ProgressBar.
type ProgressBarProps struct {
	Percent   int        // fill percentage; clamped to [0, 100] for the width
	Tone      string     // fill color token ("bg-up","bg-warn","bg-down","bg-dim","bg-fg","bg-accent"); default "bg-up"
	Class     string     // extra track spacing token ("mt-1.5","mt-2") or custom class
	FillClass string     // optional custom fill class override (e.g. "bar-fill over")
	Label     string     // optional accessible name (aria-label)
	ValueText string     // optional human-readable aria-valuetext (#253)
	TestID    string     // optional data-testid
	Extra     []uic.Node // optional overlay markers (e.g. pace tick, committed segment)
}

// ProgressBar renders the canonical rounded progress track with a colored fill.
// It shares its underlying bar renderer with MeterBar so tone, spacing, and
// track styling stay unified in one place.
func ProgressBar(props ProgressBarProps) uic.Node {
	return renderBar(barSpec{
		Value:     float64(props.Percent),
		Min:       0,
		Max:       100,
		Role:      "progressbar",
		Label:     props.Label,
		ValueText: props.ValueText,
		Tone:      props.Tone,
		Class:     props.Class,
		FillClass: props.FillClass,
		TestID:    props.TestID,
		Extra:     props.Extra,
	})
}
