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
