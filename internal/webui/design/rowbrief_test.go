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

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// "Open" stood alone on a line between a step and what the step is good for.
func TestABriefReadingStaysBesideTheTitle(t *testing.T) {
	mux := router.New()
	mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Lit("Steps"), Rows: rx.Const([]design.Row{
			{ID: "budget", Title: "Set a budget", Detail: "So that you see it early.", Reading: "Open", BriefReading: true},
			{ID: "entry", Title: "Add a transaction", Reading: "Needs an account first"}})})
	})
	page := testkit.RenderSSR(t, app.New(mux, app.WithI18n(i18n.Config{DefaultLocale: "en", Supported: []string{"en"}, Bundle: design.Bundle(copyText)})), "/t")
	_, rows, _ := strings.Cut(page.HTML, `data-row="budget"`)
	budget, entry, _ := strings.Cut(rows, `data-row="entry"`)
	if !strings.Contains(budget, `data-moves="false"`) || !strings.Contains(entry, `data-moves="true"`) {
		t.Error("the short word moves, or the long words do not")
	}
	if !strings.Contains(strings.ReplaceAll(page.CSS, " ", ""), `[data-moves="false"]{grid-column:4;grid-row:1;`) {
		t.Error("nothing keeps the short word on the line of the title")
	}
}
