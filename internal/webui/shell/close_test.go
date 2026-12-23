// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package shell

import (
	"context"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"
)

func TestCloseOnMoveClosesShellOverlays(t *testing.T) {
	side := rx.New(true)
	who := &person{shown: rx.New(choosing{open: true}), open: rx.New(true)}
	news := &bell{open: rx.New(true)}
	find := &finder{open: rx.New(true)}

	mux := router.New()
	mux.Handle("/{rest...}", func(ctx context.Context, rc *router.Context) h.Node {
		closeOnMove(ctx, rc, side, who, news, find)
		return h.Div()
	}, router.KeepAlive())

	env := testkit.New(t, testkit.WithApp(app.New(mux)), testkit.InitialURL("/accounts"))
	dom := env.MountApp()

	// Initial mount must not close overlays that opened at start (such as a locked person picker).
	if !side.Peek() || !who.open.Peek() || !news.open.Peek() || !find.open.Peek() {
		t.Fatalf("initial mount closed overlays: side=%v who=%v news=%v find=%v",
			side.Peek(), who.open.Peek(), news.open.Peek(), find.open.Peek())
	}

	dom.Router().Navigate("/budgets")
	env.Flush()
	if side.Peek() || who.open.Peek() || news.open.Peek() || find.open.Peek() {
		t.Fatalf("navigation left overlay open: side=%v who=%v news=%v find=%v",
			side.Peek(), who.open.Peek(), news.open.Peek(), find.open.Peek())
	}

	// Opening the bell and clicking a notification row (/notifications?open=1) also closes it.
	news.open.Set(true)
	dom.Router().Navigate("/budgets?open=1")
	env.Flush()
	if news.open.Peek() {
		t.Fatal("query navigation did not close bell popover")
	}
}
