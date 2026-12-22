// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The rule for the head of a panel holds on to what the widget draws, so a new version of the widget
// must not slip out from under it.
func TestButtonsOfAPanelGoBelowItsTitle(t *testing.T) {
	mux := router.New()
	mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node {
		return widgets.Panel(ctx, widgets.PanelOpts{
			Title: kit.Lit("Each month"), HeadingLevel: 2, HeaderActions: []widgets.Action{{ID: "all", Label: kit.Lit("All bills")}},
			Body: func(context.Context) h.Node { return h.Fragment() },
		})
	})
	page := testkit.RenderSSR(t, app.New(mux, app.WithGlobalCSS(design.GlobalCSS(design.Theme())...)), "/t")
	if !regexp.MustCompile(`<div[^>]* data-open="true"[^>]*><h2`).MatchString(page.HTML) {
		t.Errorf("the title is not the first thing in the head of the panel: %s", page.HTML)
	}
	if css := strings.ReplaceAll(page.CSS, " ", ""); !strings.Contains(css, "[data-open]>:is(h2,h3,h4,h5,h6):first-child{flex-basis:min-content") {
		t.Error("no rule keeps the words of the title whole")
	}
}
