// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package shell

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/testkit"
)

func TestBarStyleTightensOnNarrowPhones(t *testing.T) {
	mux := router.New()
	mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node {
		return h.Header(barStyle.Sheet(), h.Div(barEndStyle.Sheet()))
	})
	page := testkit.RenderSSR(t, app.New(mux), "/t")
	got := strings.ReplaceAll(page.CSS, " ", "")
	for _, want := range []string{
		"@media(max-width:24rem)",
		"--fw-space-nav:0",
		"--fw-space-actions:0",
		"--fw-gutter-site:var(--fw-space-xs)",
		"flex-shrink:0",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("narrow top bar CSS missing %q in:\n%s", want, got)
		}
	}
}
