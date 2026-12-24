// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func TestSafeAreaRulesCoverShellSurfaces(t *testing.T) {
	mux := router.New()
	mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node { return h.Div() })
	page := testkit.RenderSSR(t, app.New(mux, app.WithGlobalCSS(design.GlobalCSS(design.Theme())...)), "/t")
	css := strings.ReplaceAll(page.CSS, " ", "")
	for _, want := range []string{
		"--cf-safe-top:env(safe-area-inset-top,0px)",
		"--cf-safe-right:env(safe-area-inset-right,0px)",
		"--cf-safe-bottom:env(safe-area-inset-bottom,0px)",
		"--cf-safe-left:env(safe-area-inset-left,0px)",
		`header[data-sticky="true"]`,
		`nav[data-bottom-bar="true"]:not([data-embedded="true"])`,
		`padding-top:var(--cf-safe-top)`,
		`padding-left:var(--cf-safe-left)`,
		`padding-right:var(--cf-safe-right)`,
		`padding-block-end:var(--cf-safe-bottom)`,
		`[data-side="bottom"]`,
		`[data-side="start"]`,
		`[data-side="end"]`,
		`[data-side="top"]`,
		`[data-toast-width][data-flow="true"]`,
		`[data-dock][data-pinned="true"]`,
		`var(--w-bottom-bar-space,var(--cf-safe-bottom))`,
	} {
		if !strings.Contains(css, want) {
			t.Errorf("GlobalCSS missing safe-area rule fragment %q", want)
		}
	}
}
