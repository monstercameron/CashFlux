// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// A drawer with a form puts the caret in its first field, a moment after it opened and again when
// more of it has loaded. Somebody who is in another field by then stays there: their next words, or
// the Tab that takes what they picked, would go to the first field.
func TestAnOpeningDrawerLeavesTheCaretWhereSomebodyTypes(t *testing.T) {
	for _, later := range []bool{false, true} {
		name := "nothing loads"
		if later {
			name = "more loads"
		}
		t.Run(name, func(t *testing.T) {
			release := make(chan struct{})
			page := func(ctx context.Context, rc *router.Context) h.Node {
				return design.Drawer(ctx, design.DrawerOpts{
					Key: func(t *rx.Track) string { return rc.Query(t, design.OpenKey) }, Close: func() {},
					Title: func(string) kit.Text { return kit.Lit("New one") },
					Body: func(ctx context.Context, _ string, _ func()) h.Node {
						field := func(id string) h.Node {
							return h.Div(h.Label(h.Attr("for", id), h.T(id)), h.Input(h.ID(id), h.Type("text")))
						}
						if !later {
							return h.Div(field("Amount"), field("Category"))
						}
						more := design.Read(ctx, func(ctx context.Context) (string, error) {
							select {
							case <-release:
							case <-ctx.Done():
							}
							return "Note", ctx.Err()
						})
						return h.Div(field("Amount"), field("Category"), design.Load(ctx, design.LoadOpts[string]{
							Data: more, Lines: 1,
							View: func(ctx context.Context, name rx.Getter[string]) h.Node { return field(name(rx.Untracked())) },
						}))
					},
				})
			}
			s := webuitest.New(t).Open(t, "/t", "/t?open=new", page, i18n.Catalog{})
			s.User.Type(s.Field("Category"), "Clo")
			close(release)
			if later {
				s.Field("Note")
			}
			// The last of the drawer's own moves comes after 300 ms.
			for end := time.Now().Add(500 * time.Millisecond); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
				s.Flush()
				if at := s.FocusedID(); at != "Category" {
					t.Fatalf("the caret went from Category to %q", strings.TrimSpace(at))
				}
			}
		})
	}
}

// A tap on an empty spot of a form goes to the box around it, like the focus of a drawer that opens.
// The first field takes only the latter.
func TestATapOnAnEmptySpotOfAFormMovesNobodyToTheFirstField(t *testing.T) {
	page := func(ctx context.Context, rc *router.Context) h.Node {
		return design.Drawer(ctx, design.DrawerOpts{
			Key: func(t *rx.Track) string { return rc.Query(t, design.OpenKey) }, Close: func() {},
			Title: func(string) kit.Text { return kit.Lit("New one") },
			Body: func(context.Context, string, func()) h.Node {
				field := func(id string) h.Node {
					return h.Div(h.Label(h.Attr("for", id), h.T(id)), h.Input(h.ID(id), h.Type("text")))
				}
				return h.Div(field("Amount"), field("Category"))
			},
		})
	}
	s := webuitest.New(t).Open(t, "/t", "/t?open=new", page, i18n.Catalog{})
	box := func() string { // the browser gives it the focus and says so
		s.QueryAllHandles("[data-drawer-hold]")[0].Focus()
		s.QueryAll("[data-drawer-hold]")[0].DispatchEventData("focus", testkit.EventData{})
		s.Flush()
		return s.FocusedID()
	}
	if at := box(); at != "Amount" {
		t.Fatalf("the drawer opened with the caret in %q", at)
	}
	s.User.Type(s.Field("Category"), "Clo")
	if at := box(); at == "Amount" {
		t.Error("a tap on an empty spot moved the caret to the first field")
	}

	s = webuitest.New(t).Open(t, "/t", "/t?open=new", page, i18n.Catalog{})
	s.User.Type(s.Field("Category"), "Clo")
	if at := box(); at != "Category" {
		t.Errorf("a drawer that took long to open moved the caret from Category to %q", at)
	}
}

// A button in a drawer can bring a small form and stay beside it. The caret goes to that form.
func TestAFormThatAButtonBringsStartsInItsFirstField(t *testing.T) {
	page := func(ctx context.Context, rc *router.Context) h.Node {
		more := rx.New(false)
		return design.Drawer(ctx, design.DrawerOpts{
			Key: func(t *rx.Track) string { return rc.Query(t, design.OpenKey) }, Close: func() {},
			Title: func(string) kit.Text { return kit.Lit("Connect") },
			Body: func(ctx context.Context, _ string, _ func()) h.Node {
				return h.Div(h.Input(h.ID("first"), h.Type("text")), h.Button(h.ID("bring"), h.Type("button"), h.Click(func() { more.Set(true) }), h.T("Bring")),
					h.If(more.Get, func(context.Context) h.Node {
						return h.Div(design.StartInForm(ctx), h.Input(h.ID("brought"), h.Type("text")))
					}))
			},
		})
	}
	s := webuitest.New(t).Open(t, "/t", "/t?open=new", page, i18n.Catalog{})
	s.QueryAllHandles("[data-drawer-hold]")[0].Focus()
	s.QueryAll("[data-drawer-hold]")[0].DispatchEventData("focus", testkit.EventData{})
	s.User.Click(s.Find("button", "Bring"))
	s.WaitFor("the caret in the form that came", func() bool { return s.FocusedID() == "brought" })
}
