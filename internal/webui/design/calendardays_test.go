// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func TestCalendarDayRules(t *testing.T) {
	page := testkit.RenderSSR(t, app.New(router.New(), app.WithGlobalCSS(design.GlobalCSS(design.Theme())...)), "/")
	css := strings.ReplaceAll(page.CSS, " ", "")
	for _, want := range []string{
		"[data-chosen-day]{display:none",
		"td:has([data-chosen-day]){background:var(--fw-fg);color:var(--fw-bg)",
		"[data-calendar-days]{user-select:none",
		"[data-calendar-days][data-calendar-help]{display:none",
		"@media(hover:hover)and(pointer:fine){",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("missing calendar CSS rule %q", want)
		}
	}
}
