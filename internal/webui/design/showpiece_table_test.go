// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"context"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// The "Show the numbers" table scrolls inside a capped container (max-block-size: 24rem), so its
// wrapper must be keyboard-focusable (WCAG 2.1.1 / axe scrollable-region-focusable).
func TestShowpieceNumbersTableIsKeyboardScrollable(t *testing.T) {
	mux := router.New()
	mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node {
		s := &stage{
			name:  "trend",
			label: rx.Const("Balance since Mar 1"),
			parts: rx.Const([]PicturePart{{ID: "20260301", Name: "Mar 1, 2026", Value: "$100.00"}}),
		}
		return s.table(ctx, [3]kit.Text{})
	})
	bundle := i18n.NewBundle("en")
	bundle.AddCatalog("en", Copy)
	ui := app.New(mux, app.WithSetup(func(ctx context.Context) context.Context {
		return Provide(i18n.WithLocale(i18n.WithBundle(ctx, bundle), "en"), &Runtime{Commits: rx.New(uint64(0))})
	}))
	env := testkit.New(t, testkit.WithApp(ui))
	dom := env.HydrateSSR("/t")
	env.Flush()
	regions := dom.QueryAll(`[role="region"][tabindex="0"]`)
	if len(regions) != 1 {
		t.Fatalf("scrollable numbers table wrapper missing role=region tabindex=0 (got %d)", len(regions))
	}
	if got, _ := regions[0].Attr("aria-label"); got != "Balance since Mar 1" {
		t.Errorf("region aria-label = %q, want Balance since Mar 1", got)
	}
}
