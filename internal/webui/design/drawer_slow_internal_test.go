// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// TestSlowRecordDrawerShowsSkeletonAfter150ms pins R7-7-8: a deferred record drawer shows no
// skeleton before 150 ms, renders skeleton lines if the body is still held back past 150 ms, and
// replaces them once the body arrives.
func TestSlowRecordDrawerShowsSkeletonAfter150ms(t *testing.T) {
	var (
		mu      sync.Mutex
		release func()
	)
	prev := afterDrawerFirstPaint
	afterDrawerFirstPaint = func(_ context.Context, fn func()) {
		mu.Lock()
		release = fn
		mu.Unlock()
	}
	t.Cleanup(func() { afterDrawerFirstPaint = prev })

	openKey := rx.New("")
	started := rx.New(false)
	mux := router.New()
	mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node {
		return h.Div(
			h.Div(h.ID("modal-root")),
			h.If(started.Get, func(ctx context.Context) h.Node {
				return Drawer(ctx, DrawerOpts{
					Key:   openKey.Get,
					Close: func() { openKey.Set("") },
					Title: func(string) kit.Text { return kit.Lit("Payment") },
					Body: func(context.Context, string, func()) h.Node {
						return h.P(h.Data("record", ""), h.T("Coffee $4.50"))
					},
				})
			}),
		)
	})
	ui := app.New(mux, app.WithSetup(func(ctx context.Context) context.Context {
		return Provide(ctx, &Runtime{Commits: rx.New(uint64(0))})
	}))
	env := testkit.New(t, testkit.WithApp(ui))
	dom := env.HydrateSSR("/t")
	started.Set(true)
	env.Flush()

	openKey.Set("open tx-123")
	env.Flush()

	if skels := dom.QueryAll(`[role="dialog"] [aria-busy="true"]`); len(skels) != 0 {
		t.Fatalf("expected no skeleton immediately on open, found %d", len(skels))
	}
	time.Sleep(60 * time.Millisecond)
	env.Flush()
	if skels := dom.QueryAll(`[role="dialog"] [aria-busy="true"]`); len(skels) != 0 {
		t.Fatalf("expected no skeleton before 150 ms, found %d", len(skels))
	}

	// Past 150 ms with body still held back: skeleton lines must appear.
	deadline := time.Now().Add(time.Second)
	for len(dom.QueryAll(`[role="dialog"] [aria-busy="true"]`)) == 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
		env.Flush()
	}
	if skels := dom.QueryAll(`[role="dialog"] [aria-busy="true"]`); len(skels) == 0 {
		t.Fatal("expected skeleton lines after 150 ms when drawer body is still waiting")
	}

	mu.Lock()
	fn := release
	mu.Unlock()
	if fn == nil {
		t.Fatal("afterDrawerFirstPaint callback was never registered")
	}
	fn()
	env.Flush()

	if skels := dom.QueryAll(`[role="dialog"] [aria-busy="true"]`); len(skels) != 0 {
		t.Fatalf("expected skeleton to clear once body arrived, %d remain", len(skels))
	}
	if !strings.Contains(dom.Text(), "Coffee $4.50") {
		t.Fatalf("expected record body after release, got %q", dom.Text())
	}
}
