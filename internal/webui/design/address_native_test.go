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
