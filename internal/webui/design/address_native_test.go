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
)

func TestCrossPageLinkIgnoresSamePageQueryChanges(t *testing.T) {
	var evals int
	var at *router.Context
	mux := router.New()
	mux.Handle("/home", func(ctx context.Context, rc *router.Context) h.Node {
		at = rc
		return link(ctx, func(*rx.Track) string {
			evals++
			return "/accounts?open=confirm"
		}, h.T("Confirm"))
	})
	dom := testkit.New(t, testkit.WithApp(app.New(mux))).HydrateSSR("/home")
	before := evals
	at.Navigate("/home?open=look", router.WithScroll(false))
	if evals != before {
		t.Fatalf("cross-page link re-evaluated %d times on ?open=look, want 0", evals-before)
	}
	if href, _ := dom.QueryAll("a")[0].Attr("href"); href != "/accounts?open=confirm" {
		t.Fatalf("href = %q, want /accounts?open=confirm", href)
	}
}

func TestCloseDrawerReplacesHistoryEntry(t *testing.T) {
	var at *router.Context
	mux := router.New()
	mux.Handle("/home", func(_ context.Context, rc *router.Context) h.Node { at = rc; return h.Div(h.T("Home")) })
	mux.Handle("/items", func(_ context.Context, rc *router.Context) h.Node { at = rc; return h.Div(h.T("Items")) })
	testkit.New(t, testkit.WithApp(app.New(mux))).HydrateSSR("/home")

	// 1. Navigating from /home directly to /items?open=new, cancelling via CloseDrawer, then pressing
	// Back returns to /home (never reopening /items?open=new).
	at.Navigate("/items?open=new&seed=1")
	CloseDrawer(at, OpenKey, "seed")
	if loc := at.Location(rx.Untracked()); loc.Path != "/items" || loc.RawQuery != "" {
		t.Fatalf("after CloseDrawer: %+v, want /items", loc)
	}
	at.Back()
	if loc := at.Location(rx.Untracked()); loc.Path != "/home" || loc.RawQuery != "" {
		t.Fatalf("Back after CloseDrawer went to %+v, want /home", loc)
	}

	// 2. Navigating /home -> /items -> /items?open=new without cancelling: Back closes the form to /items.
	at.Navigate("/items")
	at.Navigate("/items?open=new", router.WithScroll(false))
	at.Back()
	if loc := at.Location(rx.Untracked()); loc.Path != "/items" || loc.RawQuery != "" {
		t.Fatalf("Back from uncancelled form went to %+v, want /items", loc)
	}
}
