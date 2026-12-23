// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"io"
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/theme"
)

// The look is checked again when it is read, whichever way it was saved.
func TestASavedLookIsCheckedWhenItIsRead(t *testing.T) {
	prior := appstate.Default
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	appstate.Default = app
	t.Cleanup(func() {
		appstate.Default = prior
		_ = app.Store().Close()
	})
	save := func(name, value string) {
		t.Helper()
		if err := app.SetSettingKV(name, value); err != nil {
			t.Fatal(err)
		}
	}

	save(theme.BannerKey, `{"kind":"image","value":"https://example.com/a.png","name":"Hero"}`)
	save(theme.FontsKey, `[{"family":"A","dataUrl":"https://example.com/a"},{"family":"B","dataUrl":"data:font/ttf;base64,AAAA"}]`)
	save(theme.ThemeKey, `{"name":"Mine","accent":"#123456","bgCard":"url(https://example.com/a.png)"}`)
	if b := LoadBanner(); !b.None() {
		t.Errorf("banner is %+v", b)
	}
	if fonts := LoadFonts(); len(fonts) != 1 || fonts[0].Family != "B" {
		t.Errorf("fonts are %+v", fonts)
	}
	if th := LoadTheme(); th.Accent != "#123456" || th.BgCard != theme.Default().BgCard {
		t.Errorf("theme is %+v", th)
	}

	for _, b := range append(theme.BannerPresets(), theme.ImageBanner("data:image/png;base64,AAAA", "Hero")) {
		PersistBanner(b)
		if got := LoadBanner(); got != b {
			t.Errorf("%+v came back as %+v", b, got)
		}
	}
}
