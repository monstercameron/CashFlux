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
)

// A change draws a part anew and takes the button that somebody just pressed along. The focus is then on the new
// one, unless something else has it by now.
func TestTheFocusStaysWhenItsControlIsDrawnAnew(t *testing.T) {
	for _, c := range []struct {
		name, elsewhere, want string
		another               bool // the page that comes is another one
	}{
		{name: "nothing else took it", want: "pay"},
		{name: "something else took it", elsewhere: "other", want: "other"},
		{name: "another page came", another: true, want: "main"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var says *Toaster
			page := &h.ElRef{}
			started, turn := rx.New(false), rx.New(0)
			mux := router.New()
			mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node {
				says = Use(ctx).Toasts
				return h.Div(h.Body(h.Ref(page),
					h.Main(h.ID("main"), h.TabIndex(-1),
						h.Key(turn.Get, func(_ context.Context, turn int) h.Node {
							if c.another && turn > 0 {
								return h.Fragment(h.H1(h.T("Review")), h.Button(h.ID("add"), h.Type("button"), h.T("Add 7 transactions")))
							}
							return h.Button(h.ID("pay"), h.Type("button"), h.T("Pay"))
						}),
						h.If(func(t *rx.Track) bool { return !c.another || turn.Get(t) == 0 }, func(context.Context) h.Node { return h.H1(h.T("Bills")) }),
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

			if c.another {
				return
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

// "Move $500" of a suggestion goes when it was pressed, and the nearest control was "Delete rule": a second Enter took the
// rule away as well.
func TestTheFocusDoesNotFallOnAButtonThatDeletes(t *testing.T) {
	page := &h.ElRef{}
	testkit.Mount(t, func(ctx context.Context) h.Node {
		ctx = Provide(ctx, &Runtime{Commits: rx.New(uint64(0))})
		button := func(id, label string) h.Node {
			return Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: id}, Label: kit.Lit(label)})
		}
		return h.Div(h.Ref(page), button("move", "Move $500"), button("delete", "Delete rule"), button("next", "Delete account"),
			button("add", "Add rule"), h.Input(h.ID("name"), h.Type("text")))
	}).Flush()
	for _, c := range []struct {
		from, to string
		want     bool
	}{
		{"move", "add", true}, {"move", "delete", false}, {"move", "name", false},
		{"delete", "next", true}, {"delete", "add", true}, {"name", "add", true}, {"name", "delete", false},
	} {
		if got := (spot{el: page.Find("#" + c.from)}).mayGoTo(page.Find("#" + c.to)); got != c.want {
			t.Errorf("from %q to %q: %v, want %v", c.from, c.to, got, c.want)
		}
	}
}
