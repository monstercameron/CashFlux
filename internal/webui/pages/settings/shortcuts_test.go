// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package settings_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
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

type twoLanguages struct{ settings.API }

func (t twoLanguages) Calendar(ctx context.Context) (settings.Calendar, error) {
	c, err := t.API.Calendar(ctx)
	c.Languages = []settings.Language{{Tag: "en", Name: "English"}, {Tag: "es", Name: "Español"}}
	return c, err
}

func TestLookPlacesLanguageBeforeSingleKeyShortcuts(t *testing.T) {
	s, _ := open(t, "/settings?view=appearance", func(f *fake) { f.API = twoLanguages{f.API} })
	s.WaitFor("look controls loaded", func() bool {
		text := s.Text()
		return strings.Contains(text, "Language") && strings.Contains(text, "Theme") && strings.Contains(text, "Single-key shortcuts")
	})
	text := s.Text()
	langPos := strings.Index(text, "Language")
	themePos := strings.Index(text, "Theme")
	keysPos := strings.Index(text, "Single-key shortcuts")
	if !(langPos >= 0 && themePos >= 0 && keysPos >= 0 && langPos < keysPos && themePos < keysPos) {
		t.Fatalf("expected Language (%d) and Theme (%d) before Single-key shortcuts (%d)", langPos, themePos, keysPos)
	}
}
