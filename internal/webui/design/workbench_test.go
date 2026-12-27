// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

var splitWindow = "(min-width: " + ds.Value("--fw-bp-split") + ")"

func openBench(t *testing.T, window *observers.Mocks) (*webuitest.Screen, *rx.Signal[bool]) {
	open := rx.New(false)
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Workbench(observers.WithMocks(ctx, window), design.WorkbenchOpts{
			Open: open.Get, Close: func() { open.Set(false) }, Back: kit.Lit("All tiles"), CanvasLabel: kit.Lit("Preview"), InspectorLabel: kit.Lit("Settings"),
			List: func(ctx context.Context) h.Node {
				return kit.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "food"}, Label: kit.Lit("Food"), OnClick: func() { open.Set(true) }})
			},
			Canvas: func(context.Context) h.Node { return h.P(h.T("a chart")) },
			Inspector: func(ctx context.Context) h.Node {
				return kit.TextField(ctx, kit.TextFieldOpts{Common: kit.Common{ID: "title"}, Label: kit.Lit("Title")})
			},
		})
	})
	return s, open
}

// benchShows lists the parts that are not hidden.
func benchShows(s *webuitest.Screen) string {
	var out []string
	for _, part := range s.QueryAll("[data-parts] div") {
		_, hidden := part.Attr("hidden")
		name := ""
		if role, _ := part.Attr("role"); role == "region" {
			name, _ = part.Attr("aria-label")
		}
		if _, list := part.Attr("data-bench-list"); list {
			name = "list"
		}
		if name != "" && !hidden {
			out = append(out, name)
		}
	}
	return strings.Join(out, " ")
}

func TestWorkbenchByWidth(t *testing.T) {
	window := observers.NewMocks()
	s, open := openBench(t, window)
	expect(t, benchShows(s), "list")
	open.Set(true)
	s.WaitFor("the tile", func() bool { return benchShows(s) == "Preview Settings" })
	window.SetMediaQuery(splitWindow, true)
	s.WaitFor("all three", func() bool { return benchShows(s) == "list Preview Settings" })
	open.Set(false)
	s.WaitFor("all three without a tile", func() bool { return benchShows(s) == "list Preview Settings" })
}

func TestWorkbenchOnAPhone(t *testing.T) {
	window := observers.NewMocks()
	window.SetMediaQuery(ds.BelowMD, true)
	s, _ := openBench(t, window)
	s.Press("button", "Food")
	s.WaitFor("the settings first", func() bool { return benchShows(s) == "Settings" })
	s.Fill("Title", "Groceries")
	s.Press("button", "Preview")
	s.WaitFor("the preview", func() bool { return benchShows(s) == "Preview" })
	s.Press("button", "Settings")
	s.WaitFor("the settings again", func() bool { return benchShows(s) == "Settings" })
	expect(t, s.Field("Title").Value(), "Groceries")
	s.Press("button", "All tiles")
	s.WaitFor("the list, with the focus where it was", func() bool { return benchShows(s) == "list" && focused(s) == "Food" })
}

// TestWorkbenchSwappedBodyKeepsFocus pins R7-specialist-6-3: when a page swaps its body to mount a
// Workbench (as Assistant and Studio do), focus moves into the opened region instead of dropping to
// body, both when the canvas has a field and when it only shows text/loading state.
func TestWorkbenchSwappedBodyKeepsFocus(t *testing.T) {
	for _, tc := range []struct {
		name     string
		withForm bool
		wantID   string
	}{
		{"canvas_with_field", true, "question"},
		{"canvas_region_only", false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			open := rx.New(false)
			s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
				return h.IfElse(open.Get, func(ctx context.Context) h.Node {
					return design.Workbench(ctx, design.WorkbenchOpts{
						Open: rx.Const(true), Close: func() { open.Set(false) },
						Back: kit.Lit("All conversations"), CanvasLabel: kit.Lit("Conversation"),
						List: func(context.Context) h.Node { return h.P(h.T("list")) },
						Canvas: func(ctx context.Context) h.Node {
							if tc.withForm {
								return h.Textarea(h.ID("question"))
							}
							return h.P(h.T("loading"))
						},
					})
				}, func(ctx context.Context) h.Node {
					return kit.Button(ctx, kit.ButtonOpts{
						Common: kit.Common{ID: "talk-1"}, Label: kit.Lit("March budget"),
						OnClick: func() { open.Set(true) },
					})
				})
			})
			s.Press("button", "March budget")
			s.Flush()
			if tc.wantID != "" {
				if got := s.FocusedID(); got != tc.wantID {
					t.Fatalf("after opening swapped Workbench, focused %q, want %q", got, tc.wantID)
				}
				return
			}
			// Region itself has tabindex="-1" and no explicit id, so verify the region is present and focusable.
			regions := s.QueryAll(`[role="region"][aria-label="Conversation"][tabindex="-1"]`)
			if len(regions) != 1 {
				t.Fatalf("expected focusable Conversation region with tabindex=-1, found %d", len(regions))
			}
		})
	}
}
