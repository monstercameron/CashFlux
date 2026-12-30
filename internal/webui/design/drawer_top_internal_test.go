// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"context"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// A drawer to read gave the focus to its first button and then to Close. The browser had scrolled down to that
// button by then, so with large letters the drawer of an old debt opened a whole screen below what it asks.
func TestADrawerToReadOpensAtItsTop(t *testing.T) {
	openKey, started := rx.New(""), rx.New(false)
	mux := router.New()
	mux.Layout(func(_ context.Context, _ *router.Context, outlet h.Node) h.Node {
		return h.Div(h.Body(h.If(started.Get, func(context.Context) h.Node { return outlet }), h.Div(h.ID("modal-root"))))
	}, func(mux *router.Mux) {
		mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node {
			return Drawer(ctx, DrawerOpts{
				Key: openKey.Get, Close: func() { openKey.Set("") }, Title: func(string) kit.Text { return kit.Lit("Settle an old debt") },
				Body: func(context.Context, string, func()) h.Node {
					return h.Div(h.Data("record", ""), h.P(h.T("What is asked.")), h.Button(h.ID("answer"), h.Type("button"), h.T("Count them")))
				},
			})
		})
	})
	env := testkit.New(t, testkit.WithApp(app.New(mux, app.WithSetup(func(ctx context.Context) context.Context {
		return Provide(ctx, &Runtime{Commits: rx.New(uint64(0))})
	}))))
	dom := env.HydrateSSR("/t")
	before := focusProbed.Load()
	t.Cleanup(func() { focusProbed.Store(before) })
	nobody := func(*h.ElRef) bool { return false } // as in a browser, before the dialog takes the focus
	answered := false                              // whether the first answer ever had the focus, which the drawer looks for in vain afterwards
	focusProbed.Store(&focusProbe{holds: nobody, has: nobody, lost: func(*h.ElRef) bool {
		answered = answered || dom.FocusedID() == "answer"
		return true
	}})
	started.Set(true)
	dom.Flush()
	openKey.Set("open=close")
	for range 10 {
		dom.Flush()
		time.Sleep(5 * time.Millisecond)
	}
	if answered {
		t.Error("the first answer had the focus while the drawer opened")
	}
}
