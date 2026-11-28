// SPDX-License-Identifier: MIT

//go:build js && wasm

package ui

import (
	"strconv"

	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

// StepState describes the visual and semantic status of one step in a Stepper.
type StepState uint8

const (
	// StepUpcoming marks a step not yet reached.
	StepUpcoming StepState = iota
	// StepCurrent marks the active step (emits aria-current="step").
	StepCurrent
	// StepDone marks a completed step (displays a checkmark badge).
	StepDone
)

// StepperItem describes one step in a numbered Stepper.
type StepperItem struct {
	// Key uniquely identifies the step (optional; falls back to 1-based index).
	Key string
	// Label is the step's visible title.
	Label string
	// Detail is an optional quiet caption below Label.
	Detail string
	// State is StepUpcoming, StepCurrent, or StepDone.
	State StepState
}

// StepperProps configures a Stepper progress bar.
type StepperProps struct {
	// Steps are rendered in order inside an <ol>.
	Steps []StepperItem
	// AriaLabel names the step list for assistive technology.
	AriaLabel string
	// TestID is an optional data-testid on the <ol>.
	TestID string
	// Class adds optional extra classes to the <ol>.
	Class string
}

// Stepper renders an accessible ordered list of numbered steps with done
// checkmarks, an accented active step (aria-current="step"), and muted upcoming
// steps. It owns no hooks, so it is safe to call from any render position.
func Stepper(props StepperProps) uic.Node {
	if len(props.Steps) == 0 {
		return Fragment()
	}
	classParts := []any{"stepper"}
	if props.Class != "" {
		classParts = append(classParts, props.Class)
	}
	listArgs := []any{css.Class(classParts...)}
	if props.AriaLabel != "" {
		listArgs = append(listArgs, Attr("aria-label", props.AriaLabel))
	}
	if props.TestID != "" {
		listArgs = append(listArgs, Attr("data-testid", props.TestID))
	}
	for i, step := range props.Steps {
		stateClass := "is-upcoming"
		badgeText := strconv.Itoa(i + 1)
		if step.State == StepDone {
			stateClass = "is-done"
			badgeText = "✓"
		} else if step.State == StepCurrent {
			stateClass = "is-current"
		}
		itemArgs := []any{css.Class("stepper-item", stateClass)}
		if step.State == StepCurrent {
			itemArgs = append(itemArgs, Attr("aria-current", "step"))
		}
		textArgs := []any{css.Class("stepper-text"), Span(css.Class("stepper-label"), step.Label)}
		if step.Detail != "" {
			textArgs = append(textArgs, Span(css.Class("stepper-detail"), step.Detail))
		}
		itemArgs = append(itemArgs,
			Span(css.Class("stepper-badge"), Attr("aria-hidden", "true"), badgeText),
			Div(textArgs...),
		)
		listArgs = append(listArgs, Li(itemArgs...))
	}
	return Ol(listArgs...)
}
