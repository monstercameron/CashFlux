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
	"github.com/monstercameron/GoWebFrameWerks/rx"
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
			Body: func(ctx context.Context) h.Node {
				return widgets.Panel(ctx, widgets.PanelOpts{Title: kit.Lit("Milestones"), HeadingLevel: 3, Collapsible: true, Open: rx.New(false)})
			},
		})
	})
	page := testkit.RenderSSR(t, app.New(mux, app.WithGlobalCSS(design.GlobalCSS(design.Theme())...)), "/t")
	if !regexp.MustCompile(`<div[^>]* data-open="false"[^>]*><h3[^>]*>.*?<button.*? id="[^"]*-title"[^>]*>(<!--[^>]*-->)?Milestones<`).MatchString(page.HTML) {
		t.Errorf("the title of a panel that folds is not in the button of its head: %s", page.HTML)
	}
	if !regexp.MustCompile(`<div[^>]* data-open="true"[^>]*><h2.*? id="[^"]*-title"[^>]*>(<!--[^>]*-->)?Each month<`).MatchString(page.HTML) {
		t.Errorf("the title is not the first thing in the head of the panel: %s", page.HTML)
	}
	css := strings.ReplaceAll(page.CSS, " ", "")
	for _, rule := range []string{"{flex-basis:min-content", `[id$="-title"]{font-size:min(var(--fw-text-xl),9vw)`, `button[id$="-title"]{font-size:min(var(--fw-text-xl),7.5vw)`} {
		if !strings.Contains(css, "[data-open]>:is(h2,h3,h4,h5,h6):first-child"+rule) {
			t.Errorf("no rule %s keeps the words of the title whole", rule)
		}
	}
}

// The browser scrolls to what gets the focus, and knows of the header only by this rule. Without it a
// field above the window ends up under the header. tools/webpreview/pages/keyboard.mjs looks at the pages.
func TestThePageKeepsRoomForItsHeader(t *testing.T) {
	mux := router.New()
	mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node {
		return widgets.NavBar(ctx, widgets.NavBarOpts{Brand: kit.Lit("CashFlux"), Sticky: true})
	})
	page := testkit.RenderSSR(t, app.New(mux, app.WithGlobalCSS(design.GlobalCSS(design.Theme())...)), "/t")
	css := strings.ReplaceAll(page.CSS, " ", "")
	for _, rule := range []string{
		":root{scroll-padding-top:calc(var(--bar-height,var(--fw-size-bar))+var(--fw-space-sm))",
		`header[data-sticky="true"]:is(a,button){scroll-margin-top:calc(-1*calc(var(--bar-height,var(--fw-size-bar))+var(--fw-space-sm)))`,
	} {
		if !strings.Contains(css, rule) {
			t.Errorf("no rule %s", rule)
		}
	}
	if !regexp.MustCompile(`<header[^>]* data-sticky="true"`).MatchString(page.HTML) {
		t.Errorf("the header does not say that it stays in sight: %s", page.HTML)
	}
}
