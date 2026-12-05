// SPDX-License-Identifier: MIT

//go:build js && wasm

package ui

import (
	"fmt"

	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

// MeterBarProps configures a MeterBar.
type MeterBarProps struct {
	// Value is the current measurement, clamped to [Min, Max] for the fill width.
	Value float64
	// Min and Max bound the scale. Max defaults to 100 when zero so a plain
	// percentage Meter needs only Value set.
	Min, Max float64
	// Label is the accessible name (aria-label) describing what is measured
	// (e.g. "Savings rate"). Required for screen-reader clarity.
	Label string
	// ValueText is the human-readable aria-valuetext for assistive technology
	// (e.g. "140% of monthly plan, $1,421.67 over", #253) when the clamped fill
	// percentage alone would hide overage.
	ValueText string
	// Tone is the fill color token ("bg-up","bg-warn","bg-down","bg-dim","bg-fg","bg-accent");
	// default "bg-up". "bg-accent" tracks the theme accent. Shared with ProgressBar's vocab.
	Tone string
	// Class holds extra spacing tokens for the track ("mt-1.5","mt-2").
	Class string
	// PaceMarker, when HasPaceMarker is set, draws a thin tick on the track at this
	// value, for example how far through a period the reading is. It is decorative;
	// the reading itself stays on the meter's ARIA values.
	PaceMarker    float64
	HasPaceMarker bool
	// TestID names the meter for tests. Empty adds no test id.
	TestID string
}

// MeterBar renders a static measurement gauge — disk-usage / savings-rate / "how
// full" — semantically distinct from ProgressBar (which represents task
// progress). It shares renderBar with ProgressBar so both use one track, tone,
// and spacing implementation. Display-only (no hooks), safe inside loops.
func MeterBar(props MeterBarProps) uic.Node {
	return renderBar(barSpec{
		Value:         props.Value,
		Min:           props.Min,
		Max:           props.Max,
		Role:          "meter",
		Label:         props.Label,
		ValueText:     props.ValueText,
		Tone:          props.Tone,
		Class:         props.Class,
		PaceMarker:    props.PaceMarker,
		HasPaceMarker: props.HasPaceMarker,
		TestID:        props.TestID,
	})
}

type barSpec struct {
	Value, Min, Max float64
	Role            string // "meter" or "progressbar"
	Label           string
	ValueText       string
	Tone            string
	Class           string
	FillClass       string
	PaceMarker      float64
	HasPaceMarker   bool
	TestID          string
	Extra           []uic.Node
}

func renderBar(spec barSpec) uic.Node {
	min, max := spec.Min, spec.Max
	if max == 0 {
		max = 100
	}
	v := spec.Value
	if v < min {
		v = min
	}
	if v > max {
		v = max
	}
	pct := meterPercent(v, min, max)

	track := []css.Rule{tw.H2, tw.BgTrack, tw.RoundedFull, tw.OverflowHidden}
	extraClass := ""
	switch spec.Class {
	case "mt-1.5":
		track = append(track, tw.Mt15)
	case "mt-2":
		track = append(track, tw.Mt2)
	default:
		extraClass = spec.Class
	}
	clsParts := []any{"cf-bar", css.New(track...)}
	if extraClass != "" {
		clsParts = append(clsParts, extraClass)
	}
	children := []any{css.Class(clsParts...)}
	if spec.Role != "" {
		children = append(children,
			Attr("role", spec.Role),
			Attr("aria-valuemin", fmt.Sprintf("%g", min)),
			Attr("aria-valuemax", fmt.Sprintf("%g", max)),
			Attr("aria-valuenow", fmt.Sprintf("%g", v)),
		)
		if spec.ValueText != "" {
			children = append(children, Attr("aria-valuetext", spec.ValueText))
		}
	}
	if spec.Label != "" {
		children = append(children, Attr("aria-label", spec.Label))
	}
	if spec.FillClass != "" {
		children = append(children, Div(ClassStr(spec.FillClass), Style(map[string]string{"width": fmt.Sprintf("%g%%", pct)})))
	} else {
		children = append(children,
			Div(css.Class(css.New(tw.HFull, meterToneRule(spec.Tone))),
				Style(map[string]string{"width": fmt.Sprintf("%g%%", pct)})),
		)
	}
	if spec.TestID != "" {
		children = append(children, Attr("data-testid", spec.TestID))
	}
	if spec.HasPaceMarker {
		children = append(children, Div(css.Class("cf-bar-pace"), Attr("aria-hidden", "true"),
			Style(map[string]string{"left": fmt.Sprintf("%g%%", meterPercent(spec.PaceMarker, min, max))})))
	}
	for _, e := range spec.Extra {
		if e != nil {
			children = append(children, e)
		}
	}
	return Div(children...)
}

// meterPercent maps v onto the [min, max] scale as a percentage, 0 when the scale is empty.
func meterPercent(v, min, max float64) float64 {
	if max <= min {
		return 0
	}
	return (v - min) / (max - min) * 100
}

// meterToneRule maps a tone token to its typed fill-color rule (mirrors
// ProgressBar's toneRule so the two primitives share a color vocabulary).
func meterToneRule(tone string) css.Rule {
	switch tone {
	case "bg-warn":
		return tw.BgWarn
	case "bg-down":
		return tw.BgDown
	case "bg-dim":
		return tw.BgDim
	case "bg-fg":
		return tw.BgFg
	case "bg-accent":
		return tw.BgAccent
	default:
		return tw.BgUp
	}
}
