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
