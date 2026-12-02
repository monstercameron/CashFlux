// SPDX-License-Identifier: MIT

//go:build js && wasm

package ui

import (
	"testing"

	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
)

func TestPopoverTrayRendersHeaderBodyFooter(t *testing.T) {
	node := PopoverTray(PopoverTrayProps{
		Header:    SectionHeader(SectionHeaderProps{Title: "Notifications", HeadingLevel: 3}),
		Body:      P("Alert body"),
		Footer:    Span("Footer action"),
		AriaLabel: "Notifications",
		TestID:    "notify-preview",
		Class:     "notify-panel",
	})
	if node == nil {
		t.Fatal("PopoverTray returned nil")
	}
	if node.Props["role"] != "dialog" {
		t.Fatalf("role = %v, want dialog", node.Props["role"])
	}
	if node.Props["aria-label"] != "Notifications" {
		t.Fatalf("aria-label = %v, want Notifications", node.Props["aria-label"])
	}
	if node.Props["data-testid"] != "notify-preview" {
		t.Fatalf("data-testid = %v, want notify-preview", node.Props["data-testid"])
	}
	if len(node.Children) != 3 {
		t.Fatalf("len(Children) = %d, want 3 (header, body, footer)", len(node.Children))
	}
}
