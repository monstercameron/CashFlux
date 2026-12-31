// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func TestFullMatrixRules(t *testing.T) {
	mux := router.New()
	mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node {
		return design.FullMatrix(ctx, func(ctx context.Context) h.Node {
			return widgets.MatrixTable(ctx, widgets.MatrixTableOpts{
				Common: kit.Common{ID: "year"},
				Label:  kit.Lit("Budgets in 2026"),
				Periods: []widgets.MatrixPeriod{
					{ID: "2026-01", Label: kit.Lit("Jan")},
					{ID: "2026-02", Label: kit.Lit("Feb"), Current: true},
				},
				Rows: rx.NewEqual([]widgets.MatrixRow{
					{ID: "food", Label: kit.Lit("Food"), Cells: []widgets.MatrixCell{
						{Text: "$549", Detail: "$249 over", Tone: widgets.ToneDanger},
						{Text: "$100"},
					}},
				}, nil),
			})
		})
	})
	page := testkit.RenderSSR(t, app.New(mux, app.WithI18n(i18n.Config{DefaultLocale: "en", Supported: []string{"en"}, Bundle: design.Bundle(copyText)}), app.WithGlobalCSS(design.GlobalCSS(design.Theme())...)), "/t")
	if !strings.Contains(page.HTML, `data-matrix="full"`) {
		t.Errorf("missing data-matrix=full wrapper")
	}
	if !strings.Contains(page.HTML, `data-current="true"`) {
		t.Errorf("missing current period attribute")
	}
	cssText := strings.ReplaceAll(page.CSS, " ", "")
	for _, want := range []string{
		`[data-matrix="full"]`,
		"max-height:none",
		"--fw-size-col-cell:6.5rem",
		"var(--fw-signal)",
		"white-space:nowrap",
		"scroll-snap-type:xproximity",
		`[role="columnheader"]:not([data-rowhead="true"]){scroll-snap-align:start`,
		"box-shadow:var(--fw-space-2xs)0var(--fw-space-xs)calc(-1*var(--fw-space-2xs))color-mix(insrgb,var(--fw-scrim)20%,transparent)",
	} {
		if !strings.Contains(cssText, want) {
			t.Errorf("rendered CSS missing %q", want)
		}
	}
}
