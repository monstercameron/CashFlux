// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"strings"
	"syscall/js"
	"testing"

	"github.com/monstercameron/CashFlux/internal/theme"
)

// styled puts a document in place that keeps the style element of fonts and the properties of the page.
func styled(t *testing.T) (style js.Value, properties map[string]string, attributes map[string]string) {
	t.Helper()
	properties, attributes = map[string]string{}, map[string]string{}
	function := func(run func(args []js.Value)) js.Func {
		f := js.FuncOf(func(_ js.Value, args []js.Value) any {
			run(args)
			return nil
		})
		t.Cleanup(f.Release)
		return f
	}
	style = js.Global().Get("Object").New()
	find := js.FuncOf(func(js.Value, []js.Value) any { return style })
	t.Cleanup(find.Release)
	before := js.Global().Get("document")
	t.Cleanup(func() { js.Global().Set("document", before) })
	js.Global().Set("document", map[string]any{
		"getElementById": find,
		"documentElement": map[string]any{
			"setAttribute": function(func(args []js.Value) { attributes[args[0].String()] = args[1].String() }),
			"style": map[string]any{
				"setProperty":    function(func(args []js.Value) { properties[args[0].String()] = args[1].String() }),
				"removeProperty": function(func(args []js.Value) { delete(properties, args[0].String()) }),
			},
		},
	})
	return style, properties, attributes
}

// Saved fonts and banners reach the page only when they are embedded files or plain gradients.
func TestOnlySafeAppearanceReachesThePage(t *testing.T) {
	open := txFilterInitialApp(t)
	style, properties, attributes := styled(t)
	const good = "data:font/woff2;base64,AAAA"
	if err := open.SetSettingKV(fontsStoreID, `[{"family":"Elsewhere","mime":"font/woff2","dataUrl":"https://example.com/a.woff2"},{"family":"Good","mime":"font/woff2","dataUrl":"`+good+`"}]`); err != nil {
		t.Fatal(err)
	}
	if err := open.SetSettingKV(bannerStoreID, `{"kind":"gradient","value":"linear-gradient(red, blue), url(https://example.com/a)"}`); err != nil {
		t.Fatal(err)
	}
	fonts := LoadFonts()
	if len(fonts) != 1 || fonts[0].Family != "Good" {
		t.Errorf("loaded %+v", fonts)
	}
	ApplyFonts(append(fonts, theme.FontAsset{Family: "Other", DataURL: "https://example.com/b"}))
	if css := style.Get("textContent").String(); strings.Contains(css, "example.com") || !strings.Contains(css, good) {
		t.Errorf("the style element has %q", css)
	}
	if got := AddFont(theme.FontAsset{Family: "Other", DataURL: "https://example.com/b"}); len(got) != 1 {
		t.Errorf("stored %+v", got)
	}
	PersistFonts([]theme.FontAsset{
		{Family: "Other", DataURL: "https://example.com/b"},
		{Family: "Good", MIME: "font/woff2", DataURL: good},
	})
	if raw := SettingKVGet(fontsStoreID); strings.Contains(raw, "example.com") || !strings.Contains(raw, good) {
		t.Errorf("persisted fonts %q", raw)
	}
	ApplyBanner(theme.BannerPresets()[0])
	if properties["--banner-bg"] != theme.BannerPresets()[0].Value || attributes["data-banner"] != "on" {
		t.Errorf("a preset gives %q, %q", properties, attributes)
	}
	for _, b := range []theme.Banner{LoadBanner(), theme.ImageBanner("https://example.com/a.png", "x")} {
		if ApplyBanner(b); len(properties) != 0 || attributes["data-banner"] != "off" {
			t.Errorf("%+v gives %q, %q", b, properties, attributes)
		}
	}
	if PersistBanner(theme.ImageBanner("https://example.com/a.png", "x")); strings.Contains(SettingKVGet(bannerStoreID), "example.com") {
		t.Errorf("saved %q", SettingKVGet(bannerStoreID))
	}
	if err := open.SetSettingKV(themeStoreID, `{"name":"Mine","accent":"#123456","bgBase":"url(https://example.com/b.png)","bgCard":"url(https://example.com/c.png)","fontUi":"My Font (1)","fontDisplay":"a; } url(https://example.com/d)"}`); err != nil {
		t.Fatal(err)
	}
	th := LoadTheme()
	if th.Accent != "#123456" || th.BgBase != theme.Default().BgBase || th.BgCard != theme.Default().BgCard {
		t.Errorf("loaded theme %+v", th)
	}
	rawBad := theme.Default()
	rawBad.BgBase = "url(https://example.com/e.png)"
	rawBad.FontUI = "My Font (1)"
	rawBad.FontDisplay = `"Font", url(https://example.com/f)`
	rawBad.Density = "url(https://example.com/g)"
	ApplyTheme(rawBad)
	if properties["--bg"] != theme.Default().BgBase || properties["--bg-base"] != theme.Default().BgBase {
		t.Errorf("--bg=%q --bg-base=%q", properties["--bg"], properties["--bg-base"])
	}
	if properties["--density"] != string(theme.Default().Density) || attributes["data-density"] != string(theme.Default().Density) {
		t.Errorf("--density=%q data-density=%q", properties["--density"], attributes["data-density"])
	}
	if properties["--font-ui"] != `"My Font (1)"` || !strings.HasPrefix(properties["--font-display"], `"`) {
		t.Errorf("--font-ui=%q --font-display=%q", properties["--font-ui"], properties["--font-display"])
	}
}
