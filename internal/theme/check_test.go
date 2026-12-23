// SPDX-License-Identifier: MIT

package theme

import (
	"maps"
	"strings"
	"testing"
)

const (
	someFont  = "data:font/woff2;base64,d09GMgABAAAAAA+/"
	somePhoto = "data:image/png;base64,iVBORw0KGgo="
)

// What a person can have chosen in the app works as before, exactly as it was saved.
func TestChosenFontsAndBannersStillWork(t *testing.T) {
	for _, mime := range []string{"font/woff2", "font/woff", "application/font-woff", "font/ttf", "font/sfnt",
		"application/x-font-ttf", "font/otf", "application/x-font-opentype", "application/vnd.ms-opentype",
		"application/octet-stream"} {
		f := FontAsset{Family: "My Font (1)", MIME: mime, DataURL: "data:" + mime + ";base64,AAEAAAA="}
		css := FontFaceCSS(f)
		if !strings.Contains(css, `font-family: "My Font (1)"`) || !strings.Contains(css, "url("+f.DataURL+")") {
			t.Errorf("%s: %q", mime, css)
		}
	}
	for _, mime := range []string{"image/png", "image/jpeg", "image/webp", "image/gif"} {
		b := ImageBanner("data:"+mime+";base64,AAEAAA==", "Hero")
		if got := b.CSS(); got != "url("+b.Value+")" {
			t.Errorf("%s: %q", mime, got)
		}
	}
	for _, b := range append(BannerPresets(),
		Banner{Kind: BannerGradient, Value: "radial-gradient(circle at 20% 30%, rgba(10, 20, 30, .5), hsl(20 30% 40%))"},
		Banner{Kind: BannerGradient, Value: "linear-gradient(#000, #111), linear-gradient(to right, red, blue)"}) {
		if b.CSS() != b.Value {
			t.Errorf("%q became %q", b.Value, b.CSS())
		}
	}
}

// notInline are values that are not data in the value itself, or that have something besides it.
var notInline = []string{
	"https://example.com/a.woff2",
	"//example.com/a.woff2",
	"a.woff2",
	"data:font/woff2,AAAA",
	"data:;base64,AAAA",
	"data:font/woff2;base64,",
	"data:font/woff2;base64,==",
	"data:font/woff2;base64,AAAA===",
	"data:font/woff2;base64,AA=AA",
	"data:font/woff2;base64,AAAA) format(\"woff2\"), url(https://example.com/a",
	"data:font/woff2;base64,AAAA); } body { color: red",
	"data:font/woff2;charset=a;base64,AAAA",
	"data:font/woff2);base64,AAAA",
	"data:font/woff2;base64,AA AA",
	"data:font/woff2;base64,AA\nAA",
	" https://example.com/a.woff2",
}

func TestAFontIsOnlyTheDataInItsValue(t *testing.T) {
	for _, value := range notInline {
		if css := FontFaceCSS(FontAsset{Family: "Font", MIME: "font/woff2", DataURL: value}); css != "" {
			t.Errorf("%q gives %q", value, css)
		}
	}
}

func TestTheNameOfAFontIsOnlyAName(t *testing.T) {
	for name, want := range map[string]string{
		`Plain`:                   `"Plain"`,
		`Bob's "best" \ font`:     `"Bob's \"best\" \\ font"`,
		`Größe 名`:                 `"Größe 名"`,
		"Two\nlines":              `"Two lines"`,
		`a"; } body { color: red`: `"a\"; } body { color: red"`,
	} {
		css := FontFaceCSS(FontAsset{Family: name, MIME: "font/woff2", DataURL: someFont})
		if !strings.HasPrefix(css, "@font-face { font-family: "+want+"; src: url(") {
			t.Errorf("%q gives %q", name, css)
		}
	}
}

func TestABannerLoadsNothingFromElsewhere(t *testing.T) {
	for _, value := range append([]string{
		"data:image/svg+xml;base64,AAAA",
		"data:text/html;base64,AAAA",
	}, notInline...) {
		if css := ImageBanner(value, "Hero").CSS(); css != "" {
			t.Errorf("picture %q gives %q", value, css)
		}
	}
	for _, value := range []string{
		"url(https://example.com/a.png)",
		"URL(https://example.com/a.png)",
		"u\\72l(https://example.com/a.png)",
		"linear-gradient(#000, #111), url(https://example.com/a.png)",
		"linear-gradient(#000, #111), url(a)",
		"linear-gradient(#000, #111), image-set(\"https://example.com/a.png\" 1x)",
		"linear-gradient(#000, var(--accent))",
		"linear-gradient(#000, #111); color: red",
		"linear-gradient(#000, #111) } body { color: red",
		"linear-gradient(#000, #111",
		"linear-gradient(#000, #111))",
		"linear-gradient(#000, /* */ #111)",
		"#000",
		"red",
	} {
		b := Banner{Kind: BannerGradient, Value: value, Name: "Aurora"}
		if css := b.CSS(); css != "" || b.Usable() {
			t.Errorf("gradient %q gives %q", value, css)
		}
	}
	if b := (Banner{Kind: "other", Value: BannerPresets()[0].Value}); b.Usable() || b.CSS() != "" {
		t.Error("a banner of an unknown kind is shown")
	}
}

func TestTheColorsOfAThemeAreOnlyColors(t *testing.T) {
	good := Default()
	good.BgBase, good.Accent, good.Border = "#abc", "rebeccapurple", "rgba(0, 0, 0, 0.5)"
	if vars := good.CSSVars(); vars["--bg-base"] != "#abc" || vars["--accent"] != "rebeccapurple" || vars["--border"] != good.Border {
		t.Errorf("plain colors changed: %v", vars)
	}

	const elsewhere = "url(https://example.com/a.png)"
	bad := good
	bad.BgBase, bad.BgCard, bad.Border, bad.Text = elsewhere, elsewhere, elsewhere, elsewhere
	bad.TextDim, bad.Accent, bad.Up, bad.Down = elsewhere, elsewhere, elsewhere, elsewhere
	bad.FontUI, bad.FontDisplay = "a; } "+elsewhere, elsewhere
	data, err := bad.ToJSON()
	if err != nil {
		t.Fatal(err)
	}
	read, err := FromJSON(data)
	if err != nil {
		t.Fatal(err)
	}
	if read.BgCard != Default().BgCard || read.Down != Default().Down {
		t.Errorf("the theme that was read has %q and %q", read.BgCard, read.Down)
	}
	for _, th := range []Theme{bad, read} {
		for name, value := range th.CSSVars() {
			// In quotes it is a name and loads nothing.
			if strings.Contains(quotedName.ReplaceAllString(value, ""), "url") {
				t.Errorf("%s is %q", name, value)
			}
		}
	}
}

func TestFontNamesInAThemeStayAsTheyAre(t *testing.T) {
	for value, want := range map[string]string{
		"Inter":                          "Inter",
		"IBM Plex Sans, sans-serif":      "IBM Plex Sans, sans-serif",
		`"Font (1)", 'Other', serif`:     `"Font (1)", 'Other', serif`,
		"My Font (1)":                    `"My Font (1)"`,
		"Bob's Font":                     `"Bob's Font"`,
		`"Font", url(https://a.example)`: `"\"Font\", url(https://a.example)"`,
	} {
		th := Default()
		th.FontUI, th.FontDisplay = value, value
		if vars := th.CSSVars(); vars["--font-ui"] != want || vars["--font-display"] != want {
			t.Errorf("%q gives %q and %q, want %q", value, vars["--font-ui"], vars["--font-display"], want)
		}
	}
}

func TestCheckSavedKeepsWhatCanBeUsed(t *testing.T) {
	good := map[string]string{
		// The spaces and the unknown field show that nothing is written anew.
		FontsKey:     `[ {"family":"My Font (1)","mime":"font/woff2","dataUrl":"` + someFont + `","more":1} ]`,
		BannerKey:    `{ "kind":"image","value":"` + somePhoto + `","name":"Hero"}`,
		ThemeKey:     `{ "name":"Mine","accent":"#123456","more":1}`,
		"other":      "url(https://example.com)",
		"cashflux:x": "{",
	}
	got := maps.Clone(good)
	CheckSaved(got)
	if !maps.Equal(got, good) {
		t.Errorf("changed to %v", got)
	}

	unreadable := map[string]string{FontsKey: "x", BannerKey: "x", ThemeKey: "dark"}
	got = maps.Clone(unreadable)
	CheckSaved(got)
	if !maps.Equal(got, unreadable) {
		t.Errorf("unreadable values changed to %v", got)
	}
	CheckSaved(nil)
	none := map[string]string{BannerKey: `{"kind":"none"}`, FontsKey: "[]"}
	if CheckSaved(none); len(none) != 2 {
		t.Errorf("the choice of no banner is gone: %v", none)
	}
}

func TestCheckSavedTakesTheRestOut(t *testing.T) {
	got := map[string]string{
		FontsKey: `[{"family":"A","mime":"font/woff2","dataUrl":"https://example.com/a"},` +
			`{"family":"B","mime":"font/woff2","dataUrl":"` + someFont + `"}]`,
		BannerKey: `{"kind":"image","value":"https://example.com/a.png","name":"Hero"}`,
		ThemeKey:  `{"name":"Mine","accent":"#123456","bgCard":"url(https://example.com/a.png)"}`,
	}
	CheckSaved(got)
	if strings.Contains(got[FontsKey], "example.com") || !strings.Contains(got[FontsKey], someFont) {
		t.Errorf("fonts: %q", got[FontsKey])
	}
	if banner, ok := got[BannerKey]; ok {
		t.Errorf("banner: %q", banner)
	}
	if strings.Contains(got[ThemeKey], "example.com") || !strings.Contains(got[ThemeKey], "#123456") {
		t.Errorf("theme: %q", got[ThemeKey])
	}

	only := map[string]string{FontsKey: `[{"family":"A","dataUrl":"https://example.com/a"}]`}
	if CheckSaved(only); len(only) != 0 {
		t.Errorf("left: %v", only)
	}
}
