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
)

// A change draws a part anew and takes the button that somebody just pressed along. The focus is then on the new
// one, unless something else has it by now.
func TestTheFocusStaysWhenItsControlIsDrawnAnew(t *testing.T) {
	for _, c := range []struct {
		name, elsewhere, want string
	}{
		{name: "nothing else took it", want: "pay"},
		{name: "something else took it", elsewhere: "other", want: "other"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var says *Toaster
			page := &h.ElRef{}
			started, turn := rx.New(false), rx.New(0)
			mux := router.New()
			mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node {
				says = Use(ctx).Toasts
				return h.Div(h.Body(h.Ref(page),
					h.Main(
						h.Key(turn.Get, func(context.Context, int) h.Node { return h.Button(h.ID("pay"), h.Type("button"), h.T("Pay")) }),
						h.Button(h.ID("other"), h.Type("button"), h.T("Other"))),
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
			wireTestFocus(t, dom, &atomic.Bool{})
			probe := *focusProbed.Load()
			probe.identity = func(*h.ElRef) (string, string) { return "pay", "Pay" }
			focusProbed.Store(&probe)

			pay := page.Find("#pay")
			pay.Focus()
			says.spot = spotOf(pay) // as noteFocus does, which asks for ":focus"
			turn.Set(1)
			env.Flush()
			if c.elsewhere != "" {
				page.Find("#" + c.elsewhere).Focus()
			}
			says.passOn(page)
			if got := dom.FocusedID(); got != c.want {
				t.Errorf("the focus is on %q, want %q", got, c.want)
			}

			// A list that folds takes its controls out of reach, though they are still in the page.
			at := spot{el: pay, within: page}
			if at.again("pay") == nil {
				t.Error("the new control is not found")
			}
			probe.inFold = func(*h.ElRef) bool { return true }
			if at.again("pay") != nil {
				t.Error("the focus would go to a control that is folded away")
			}
		})
	}
}
