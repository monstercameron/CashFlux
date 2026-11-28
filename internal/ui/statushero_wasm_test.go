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

func TestStatusHeroRendersToneLiveRegionAndSlots(t *testing.T) {
	cases := []struct {
		name, tone, wantClass string
	}{
		{"positive", StatusHeroPositive, "status-hero-positive"},
		{"warn", StatusHeroWarn, "status-hero-warn"},
		{"danger", StatusHeroDanger, "status-hero-danger"},
		{"accent", StatusHeroAccent, "status-hero-accent"},
		{"unknown defaults to neutral", "unexpected", "status-hero-neutral"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := render.New(t)
			defer f.Cleanup()
			f.Render(StatusHero(StatusHeroProps{
				Tone:     tc.tone,
				Title:    "Synced",
				Subtitle: "Everything is up to date.",
				Pills:    []uic.Node{Pill(PillProps{Label: "Encrypted", Tone: PillPositive})},
				Action:   Button(Attr("data-testid", "hero-act"), "Sync now"),
				Notice:   Callout(CalloutProps{Tone: CalloutWarn, Body: Span("Retrying soon"), TestID: "hero-note"}),
				Footer:   Div(Attr("data-testid", "hero-foot"), "Footer content"),
				TestID:   "hero",
			}))
			root := uiNodeByTestID(f, "hero")
			if root == nil {
				t.Fatal("StatusHero root is missing")
			}
			if !containsClass(root.Attr("class"), "status-hero") || !containsClass(root.Attr("class"), tc.wantClass) {
				t.Fatalf("class = %q, want status-hero and %s", root.Attr("class"), tc.wantClass)
			}
			h2s := f.AllByTag("h2")
			if len(h2s) != 1 || h2s[0].Text() != "Synced" {
				t.Fatalf("h2s = %d, want single Synced heading", len(h2s))
			}
			live := false
			for _, d := range f.AllByTag("div") {
				if d.Attr("role") == "status" && d.Attr("aria-live") == "polite" {
					live = true
				}
			}
			if !live {
				t.Fatal("StatusHero missing polite status live region")
			}
			if buttonByTestID(f, "hero-act") == nil || uiNodeByTestID(f, "hero-note") == nil || uiNodeByTestID(f, "hero-foot") == nil {
				t.Fatal("StatusHero dropped an optional slot")
			}
			if !strings.Contains(root.Text(), "Encrypted") {
				t.Fatalf("hero text %q missing pill label", root.Text())
			}
		})
	}
}
