// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"context"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

func wireTestFocus(t *testing.T, dom *testkit.TestDOM, inToast *bool) {
	t.Helper()
	prevHolds, prevHas, prevLost := holdsFocus, hasFocus, focusLost
	t.Cleanup(func() {
		holdsFocus, hasFocus, focusLost = prevHolds, prevHas, prevLost
	})
	holdsFocus = func(el *h.ElRef) bool {
		if dom.FocusedID() != "" {
			return el != nil && el.IsConnected() && el.Find("#"+dom.FocusedID()).IsConnected()
		}
		return *inToast && el != nil && el.IsConnected() && el.Closest("[data-toast-width]").IsConnected()
	}
	hasFocus = func(el *h.ElRef) bool {
		id := dom.FocusedID()
		return id != "" && el != nil && el.IsConnected() && el.Closest("#"+id).IsConnected()
	}
	focusLost = func(*h.ElRef) bool {
		return dom.FocusedID() == "" && !*inToast
	}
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

	inToast := false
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
	inToast = true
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
