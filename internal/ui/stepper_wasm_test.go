// SPDX-License-Identifier: MIT

//go:build js && wasm

package ui

import (
	"strings"
	"testing"

	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
)

func TestStepperMarksDoneCurrentAndUpcomingSteps(t *testing.T) {
	f := render.New(t)
	defer f.Cleanup()
	f.Render(Stepper(StepperProps{
		AriaLabel: "Setup steps",
		TestID:    "steps",
		Steps: []StepperItem{
			{Key: "one", Label: "Choose where", State: StepDone},
			{Key: "two", Label: "Sign in", State: StepCurrent},
			{Key: "three", Label: "Protect", State: StepUpcoming},
		},
	}))
	items := f.AllByTag("li")
	if len(items) != 3 {
		t.Fatalf("stepper items = %d, want 3", len(items))
	}
	if !containsClass(items[0].Attr("class"), "is-done") || !strings.Contains(items[0].Text(), "✓") {
		t.Fatalf("step 1 = %q / %q, want done with checkmark", items[0].Attr("class"), items[0].Text())
	}
	if items[0].Attr("aria-current") != "" {
		t.Fatal("completed step must not carry aria-current")
	}
	if !containsClass(items[1].Attr("class"), "is-current") || items[1].Attr("aria-current") != "step" {
		t.Fatalf("step 2 missing current state / aria-current=step")
	}
	if !containsClass(items[2].Attr("class"), "is-upcoming") || items[2].Attr("aria-current") != "" {
		t.Fatalf("step 3 should be upcoming without aria-current")
	}
}
