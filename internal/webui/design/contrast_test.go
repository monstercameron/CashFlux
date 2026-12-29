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

// With a contrast theme of the system the browser takes every background away. The rules that bring back
// the bars and what is chosen hold on to what the widgets draw.
func TestAContrastThemeKeepsBarsAndWhatIsChosen(t *testing.T) {
	mux := router.New()
	mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node {
		return h.Main(
			kit.Segmented(ctx, kit.SegmentedOpts{Label: kit.Lit("Show"), Value: rx.New("month"),
				Options: []kit.Option{{Value: "month", Label: kit.Lit("Month")}, {Value: "year", Label: kit.Lit("Year")}}}),
			design.Rows(ctx, design.RowsOpts{Label: kit.Lit("Budgets"), Rows: rx.Const([]design.Row{{ID: "food", Title: "Food", Meter: &design.Meter{Percent: 54}}})}))
	})
	page := testkit.RenderSSR(t, app.New(mux, app.WithGlobalCSS(design.GlobalCSS(design.Theme())...)), "/t")
	for what, markup := range map[string]string{
		"the chosen button": `role="group"[^>]*data-orientation="horizontal"[^>]*>(<!--[^>]*-->)*<button[^>]*aria-pressed="true"`,
		"the bar":           `<div[^>]*role="meter"`,
	} {
		if !regexp.MustCompile(markup).MatchString(page.HTML) {
			t.Errorf("%s is drawn in another way than the rule expects", what)
		}
	}
	css := strings.ReplaceAll(page.CSS, " ", "")
	for _, rule := range []string{
		`:is(span,div):is(:empty,[role="meter"]){forced-color-adjust:none`,
		`>button[aria-pressed="true"]{forced-color-adjust:none;background:Highlight;color:HighlightText`,
		`outline:var(--fw-border-width)solidCanvasText`,
	} {
		if !strings.Contains(css, rule) {
			t.Errorf("no rule %s", rule)
		}
	}
}

// The cross of Cancel is a background as well. Without a rule of its own there is a gap before the word.
func TestAContrastThemeKeepsTheCrossOfCancel(t *testing.T) {
	mux := router.New()
	mux.Handle("/t", func(context.Context, *router.Context) h.Node { return h.Main() })
	page := testkit.RenderSSR(t, app.New(mux, app.WithGlobalCSS(design.GlobalCSS(design.Theme())...)), "/t")
	css := strings.ReplaceAll(page.CSS, " ", "")
	if rule := `:has(+button[type="submit"])::before{forced-color-adjust:none;background:ButtonText`; !strings.Contains(css, rule) {
		t.Errorf("no rule %s", rule)
	}
}

func TestGhostButtonCarriesDataGhostAndHighContrastRules(t *testing.T) {
	mux := router.New()
	mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node {
		return h.Main(
			design.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Edit"), Variant: kit.Ghost}),
			design.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Save"), Variant: kit.Outline}),
			design.Panel(ctx, widgets.PanelOpts{
				Title:         kit.Lit("Details"),
				HeaderActions: []widgets.Action{{ID: "hdr-edit", Label: kit.Lit("Edit"), Variant: kit.Ghost}},
				Body:          func(context.Context) h.Node { return h.P(h.T("Body")) },
			}),
		)
	})
	page := testkit.RenderSSR(t, app.New(mux, app.WithGlobalCSS(design.GlobalCSS(design.Theme())...)), "/t")
	if got := len(regexp.MustCompile(`<button[^>]*data-ghost`).FindAllString(page.HTML, -1)); got != 2 {
		t.Errorf("expected 2 ghost buttons (design.Button + design.Panel HeaderActions) with data-ghost, got %d", got)
	}
	css := strings.ReplaceAll(page.CSS, " ", "")
	for _, want := range []string{
		`[data-theme="contrast"][data-ghost]{border-color:var(--fw-border-strong)`,
		`[data-theme="contrast"][data-bare="true"]{margin-inline-end:0`,
	} {
		if !strings.Contains(css, want) {
			t.Errorf("missing High Contrast rule %s", want)
		}
	}
}
