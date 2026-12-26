// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package settings_test

import (
	"context"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/settings"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func TestSingleKeyShortcutsToggleInSettings(t *testing.T) {
	app := webuitest.New(t)
	var pageCtx context.Context
	s := app.Open(t, "/settings", "/settings?view=appearance", func(ctx context.Context, rc *router.Context) h.Node {
		pageCtx = ctx
		return page.Page(page.Example())(ctx, rc)
	}, page.Copy)

	s.WaitFor("single-key shortcuts switch", func() bool {
		return len(s.QueryAll(`input[type="checkbox"][id*="singleKeys"], button[role="switch"][id*="singleKeys"]`)) > 0 ||
			s.ByRole("switch", "Single-key shortcuts").Exists()
	})
	if !design.SingleKeysEnabled(pageCtx)(rx.Untracked()) {
		t.Fatal("single-key shortcuts should start enabled")
	}
	s.Press("switch", "Single-key shortcuts")
	s.WaitFor("single-key shortcuts disabled", func() bool {
		return !design.SingleKeysEnabled(pageCtx)(rx.Untracked())
	})
	s.Press("switch", "Single-key shortcuts")
	s.WaitFor("single-key shortcuts re-enabled", func() bool {
		return design.SingleKeysEnabled(pageCtx)(rx.Untracked())
	})
}
