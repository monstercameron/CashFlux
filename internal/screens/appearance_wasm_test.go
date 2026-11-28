// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/uistate"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

func TestAppearanceRendersHeroModeAndThemeEditorCards(t *testing.T) {
	fixture := render.New(t)
	defer fixture.Cleanup()
	fixture.Render(Body(uic.CreateElement(Appearance)))
	fixture.Stabilize()

	text := fixture.Text()
	for _, want := range []string{
		uistate.T("app1.title"),
		uistate.T("app1.modeCardTitle"),
		uistate.T("app1.presetsCardTitle"),
		uistate.T("app1.typographyCardTitle"),
		uistate.T("app1.bannerCardTitle"),
		uistate.T("app1.backupCardTitle"),
		"Forest",
		"Midnight",
		"Paper",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("Appearance omitted %q: %q", want, text)
		}
	}

	var hasModeSection, hasStatusHero, hasDensityRow bool
	for _, el := range fixture.AllByTag("div") {
		if el.Attr("id") == "sec-appearance-mode" {
			hasModeSection = true
		}
		if el.Attr("data-testid") == "appearance-density" {
			hasDensityRow = true
		}
	}
	for _, el := range fixture.AllByTag("section") {
		if el.Attr("data-testid") == "appearance-status-card" {
			hasStatusHero = true
		}
	}
	if !hasModeSection || !hasStatusHero || !hasDensityRow {
		t.Fatalf("missing required Appearance landmarks: mode=%v hero=%v density=%v", hasModeSection, hasStatusHero, hasDensityRow)
	}
}
