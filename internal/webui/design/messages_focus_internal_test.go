// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

func wireTestFocus(t *testing.T, dom *testkit.TestDOM, inToast *atomic.Bool) {
	t.Helper()
	before := focusProbed.Load()
	t.Cleanup(func() { focusProbed.Store(before) })
	focusProbed.Store(&focusProbe{
		holds: func(el *h.ElRef) bool {
			if dom.FocusedID() != "" {
				return el != nil && el.IsConnected() && el.Find("#"+dom.FocusedID()).IsConnected()
			}
			return inToast.Load() && el != nil && el.IsConnected() && el.Closest("[data-toast-width]").IsConnected()
		},
		has: func(el *h.ElRef) bool {
			id := dom.FocusedID()
			return id != "" && el != nil && el.IsConnected() && el.Closest("#"+id).IsConnected()
		},
		lost: func(*h.ElRef) bool { return dom.FocusedID() == "" && !inToast.Load() },
	})
}

// TestDismissButtonReturnsFocusWithMotionOn pins R7-specialist-6-2: closing a message via its ×
// button while motion is enabled must return focus to the control the person came from before the
// exit transition removes the button from the DOM.
func TestDismissButtonReturnsFocusWithMotionOn(t *testing.T) {
	var says *Toaster
	btnRef := &h.ElRef{}
	started := rx.New(false)
	mux := router.New()
	mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node {
		says = Use(ctx).Toasts
		return h.Div(h.Body(
			h.Main(h.Button(h.ID("origin-btn"), h.Ref(btnRef), h.Type("button"), h.T("Save"))),
			h.Div(h.ID("modal-root")),
			h.If(started.Get, func(ctx context.Context) h.Node { return says.Node(ctx) }),
		))
	})
	ui := app.New(mux, app.WithSetup(func(ctx context.Context) context.Context {
		return Provide(ctx, &Runtime{Commits: rx.New(uint64(0))})
	}))
	env := testkit.New(t, testkit.WithApp(ui))
	env.SetReducedMotion(false)
	dom := env.HydrateSSR("/t")
	started.Set(true)
	env.Flush()

	var inToast atomic.Bool
	wireTestFocus(t, dom, &inToast)

	btnRef.Focus()
	says.setLeft(btnRef)
	says.Show(widgets.Toast{ID: "outcome", Text: kit.Lit("Saved"), Duration: -1})
	env.Flush()

	handles := dom.QueryAllHandles(`[data-toast-width] button[data-icon="true"]`)
	buttons := dom.QueryAll(`[data-toast-width] button[data-icon="true"]`)
	if len(handles) == 0 || len(buttons) == 0 {
		t.Fatalf("dismiss button not found in toast region")
	}
	handles[0].Focus()
	inToast.Store(true)
	env.Flush()
	if got := dom.FocusedID(); got == "origin-btn" {
		t.Fatalf("expected focus to leave origin-btn onto × button")
	}

	buttons[0].Click()
	env.Flush()
	if got := dom.FocusedID(); got != "origin-btn" {
		t.Errorf("after clicking × with motion on, focused %q, want origin-btn", got)
	}
}

// TestEscapeOnFocusedMessageDismissesAndReturnsFocus pins R6-7: pressing Escape while focus is on a
// toast dismisses that toast and returns focus to where the person came from.
func TestEscapeOnFocusedMessageDismissesAndReturnsFocus(t *testing.T) {
	var says *Toaster
	btnRef := &h.ElRef{}
	started := rx.New(false)
	mux := router.New()
	mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node {
		says = Use(ctx).Toasts
		return h.Div(h.Body(
			h.Main(h.Button(h.ID("origin-btn"), h.Ref(btnRef), h.Type("button"), h.T("Save"))),
			h.Div(h.ID("modal-root")),
			h.If(started.Get, func(ctx context.Context) h.Node { return says.Node(ctx) }),
		))
	})
	ui := app.New(mux, app.WithSetup(func(ctx context.Context) context.Context {
		return Provide(ctx, &Runtime{Commits: rx.New(uint64(0))})
	}))
	env := testkit.New(t, testkit.WithApp(ui))
	env.SetReducedMotion(true)
	dom := env.HydrateSSR("/t")
	started.Set(true)
	env.Flush()

	var inToast atomic.Bool
	wireTestFocus(t, dom, &inToast)

	btnRef.Focus()
	says.setLeft(btnRef)
	says.Show(widgets.Toast{
		ID:          "outcome",
		Text:        kit.Lit("Saved"),
		Duration:    -1,
		ActionLabel: kit.Lit("Undo"),
		OnAction:    func() {},
	})
	env.Flush()

	handles := dom.QueryAllHandles(`[data-toast-width] button`)
	if len(handles) == 0 {
		t.Fatal("toast button not found")
	}
	handles[0].Focus()
	inToast.Store(true)
	env.Flush()

	dom.DispatchDocumentEventData("keydown", testkit.EventData{Key: "Escape"})
	env.Flush()
	if got := dom.FocusedID(); got != "origin-btn" {
		t.Errorf("after Escape on focused toast, focused %q, want origin-btn", got)
	}
	if left := dom.QueryAll(`[data-toast-width] [data-tone]`); len(left) != 0 {
		t.Errorf("expected toast to be dismissed after Escape, %d remain", len(left))
	}
}

// The Stack of Widgets says data-row for its direction. A button in one that was drawn anew gave the focus to the first
// list on the page that stood in such a Stack: an answer about an import scrolled the page by 369 px.
func TestTheFocusOfAButtonInAStackGoesToNoList(t *testing.T) {
	var says *Toaster
	page, turn, started := &h.ElRef{}, rx.New(0), rx.New(false)
	mux := router.New()
	mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node {
		says = Use(ctx).Toasts
		stack := func(inside h.Node) h.Node {
			return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{func(context.Context) h.Node { return inside }}})
		}
		return h.Div(h.Body(h.Ref(page),
			h.Main(h.TabIndex(-1), h.ID("main"),
				h.Key(turn.Get, func(context.Context, int) h.Node {
					return stack(h.Button(h.ID("answer"), h.Type("button"), h.T("Mar 4")))
				}),
				stack(h.Ul(h.Li(h.Data("row", "line"), h.A(h.ID("line"), h.Data(controlKey, "title"), h.Href("?line=1"), h.T("Coffee House")))))),
			h.Div(h.ID("modal-root")),
			h.If(started.Get, func(ctx context.Context) h.Node { return says.Node(ctx) }),
		))
	})
	env := testkit.New(t, testkit.WithApp(app.New(mux, app.WithSetup(func(ctx context.Context) context.Context {
		return Provide(ctx, &Runtime{Commits: rx.New(uint64(0))})
	}))))
	dom := env.HydrateSSR("/t")
	started.Set(true)
	env.Flush()
	var inToast atomic.Bool
	wireTestFocus(t, dom, &inToast)
	answer := page.Find("#answer")
	answer.Focus()
	says.setLeft(answer)
	if says.leftPlace != (place{}) {
		t.Errorf("a button in a stack is in the row %+v", says.leftPlace)
	}
	if rows := rowsIn(page); len(rows) != 1 || rows[0].Data("row") != "line" {
		t.Errorf("%d rows are on the page, want the one of the list", len(rows))
	}
	if row := rowOf(page.Find("#line")); row != "line" {
		t.Errorf("the title of the line is in the row %q", row)
	}
}

// In a narrow box a name, its sentence and Undo stand under one another, and the message covers "Add account"
// on the page where somebody starts.
func TestAMessageIsWideEnoughToStayLow(t *testing.T) {
	started, mux := rx.New(false), router.New()
	mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node {
		return h.Div(h.Main(), h.Div(h.ID("modal-root")), h.If(started.Get, Use(ctx).Toasts.Node))
	})
	env := testkit.New(t, testkit.WithApp(app.New(mux, app.WithSetup(func(ctx context.Context) context.Context {
		return Provide(ctx, &Runtime{Commits: rx.New(uint64(0))})
	}))))
	dom := env.HydrateSSR("/t")
	started.Set(true)
	env.Flush()
	if boxes, wide := dom.QueryAll("[data-toast-width]"), dom.QueryAll(`[data-toast-width="panel"]`); len(boxes) != 1 || len(wide) != 1 {
		t.Errorf("%d of %d places for messages are wide", len(wide), len(boxes))
	}
}
