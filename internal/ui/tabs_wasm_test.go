// SPDX-License-Identifier: MIT

//go:build js && wasm

package ui

import (
	"strings"
	"testing"

	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

func TestTabStripAndTabPanelRenderSlidingControlsAndDirectionalClass(t *testing.T) {
	var picked string
	order := []string{"first", "second", "third"}

	fixture := render.New(t)
	defer fixture.Cleanup()
	fixture.Render(Body(uic.CreateElement(func() uic.Node {
		return Div(
			TabStrip(TabStripProps{
				Label:    "Sample sections",
				Selected: "second",
				TestID:   "sample-tabs",
				Options: []SegOption{
					{Value: "first", Label: "First"},
					{Value: "second", Label: "Second"},
					{Value: "third", Label: "Third"},
				},
				OnSelect: func(v string) { picked = v },
			}),
			TabPanel(TabPanelProps{
				Class:  TabPanelClass(order, "first", "second"),
				TestID: "sample-panel",
				Tab:    "second",
				Body:   P("Second panel body"),
			}),
		)
	})))
	fixture.Stabilize()

	findDivByTestID := func(id string) *render.QueryNode {
		for _, node := range fixture.AllByTag("div") {
			if node.Attr("data-testid") == id {
				return node
			}
		}
		return nil
	}

	strip := findDivByTestID("sample-tabs")
	if strip == nil {
		t.Fatal("TabStrip container missing")
	}
	if !strings.Contains(strip.Attr("class"), "cf-tab-strip") {
		t.Fatalf("TabStrip class = %q, want cf-tab-strip", strip.Attr("class"))
	}

	panel := findDivByTestID("sample-panel")
	if panel == nil {
		t.Fatal("TabPanel container missing")
	}
	if cls := panel.Attr("class"); !strings.Contains(cls, "cf-tab-panel") || !strings.Contains(cls, "is-enter-next") {
		t.Fatalf("TabPanel class = %q, want cf-tab-panel is-enter-next", cls)
	}
	if got := panel.Attr("data-tab"); got != "second" {
		t.Fatalf("TabPanel data-tab = %q, want second", got)
	}

	for _, btn := range fixture.AllByTag("button") {
		if btn.Attr("data-seg-value") == "second" {
			if btn.Attr("role") != "tab" || btn.Attr("aria-selected") != "true" {
				t.Fatalf("active tab role=%q aria-selected=%q, want tab/true", btn.Attr("role"), btn.Attr("aria-selected"))
			}
		}
		if btn.Attr("data-seg-value") == "third" {
			btn.Click()
			break
		}
	}
	if picked != "third" {
		t.Fatalf("OnSelect = %q, want third", picked)
	}
}
