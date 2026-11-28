// SPDX-License-Identifier: MIT

//go:build js && wasm

package ui

import (
	"testing"

	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

func TestSectionHeaderRendersHeadingBadgeSubtitleAndActions(t *testing.T) {
	node := SectionHeader(SectionHeaderProps{
		Title:        "Findings",
		Subtitle:     "Checks that noticed something worth reviewing.",
		HeadingLevel: 3,
		Badge:        Pill(PillProps{Label: "12", Tone: PillAttention}),
		Actions:      ActionButton(ActionButtonProps{Label: "Refresh", Kind: ActionQuiet}),
		TestID:       "sec-head-test",
	})
	if node == nil {
		t.Fatal("SectionHeader returned nil")
	}
	if node.Props["data-testid"] != "sec-head-test" {
		t.Fatalf("data-testid = %v, want sec-head-test", node.Props["data-testid"])
	}
}

func TestFindingRowRendersSeverityAmountAndActions(t *testing.T) {
	node := FindingRow(FindingRowProps{
		Severity: FindingAlert,
		Title:    "Rewards Credit Card may have been missed",
		Amount:   "$220.00",
		Detail:   "Payment was due Nov 22.",
		Meta:     []uic.Node{Pill(PillProps{Label: "Worth a look", Tone: PillAttention})},
		Actions:  ActionButton(ActionButtonProps{Label: "Open bills", Kind: ActionQuiet}),
		TestID:   "finding-row-test",
	})
	if node == nil {
		t.Fatal("FindingRow returned nil")
	}
	if node.Props["data-severity"] != "alert" {
		t.Fatalf("data-severity = %v, want alert", node.Props["data-severity"])
	}
	if node.Props["data-testid"] != "finding-row-test" {
		t.Fatalf("data-testid = %v, want finding-row-test", node.Props["data-testid"])
	}
}
