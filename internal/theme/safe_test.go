// SPDX-License-Identifier: MIT

package theme

import (
	"encoding/json"
	"maps"
	"strings"
	"testing"
)

const (
	fontData  = "data:font/woff2;base64,d09GMgABAAAA"
	imageData = "data:image/png;base64,iVBORw0KGgo="
)

// notEmbedded are values that are not a standard padded base64 data URL of mime.
func notEmbedded(mime string) []string {
	ok := "data:" + mime + ";base64,"
	return []string{
		"", " ", "https://example.com/a", "http://example.com/a", "//example.com/a", "/a", "a", "blob:x", "data:", ok, ok + "AAA", ok + "AA=A", ok + "====",
		" " + ok + "AAAA", ok + "AAAA ", ok + "AA\nAA", ok + "AAAA)", ok + "AAAA);", ok + "AAAA\"", ok + "AAAA'", ok + "AAAA}", ok + "AA\\A",
		ok + "AAA-", ok + "AAA_", ok + "AAAA,url(//a)", "data:" + mime + ",AAAA", "data:" + mime + ";charset=x;base64,AAAA", "DATA:" + mime + ";base64,AAAA",
		"data:" + mime + " ;base64,AAAA", "data:text/html;base64,AAAA", "data:image/svg+xml;base64,AAAA", "data:text/css;base64,AAAA", "data:;base64,AAAA",
	}
}

// Git history (d7d17820f, 1a67e7369, dbcee457d) shows font uploads have always been validated against
// fontFormats and encoded with base64.StdEncoding via artifacts.DataURL: no earlier version ever
// stored application/octet-stream, another MIME, or unpadded base64.
func TestFontsMatchEveryFormatUploadEverAccepted(t *testing.T) {
	for mime, format := range fontFormats {
		css := FontFaceCSS(FontAsset{Family: "Mine", DataURL: "data:" + mime + ";base64,AAA="})
		if want := `@font-face { font-family: "Mine"; src: url(data:` + mime + `;base64,AAA=) format("` + format + `"); font-display: swap; }`; css != want {
			t.Errorf("got  %s\nwant %s", css, want)
		}
	}
	if css := FontFaceCSS(FontAsset{Family: "Open Sans", DataURL: "data:FONT/WOFF2;base64,AAA="}); !strings.Contains(css, `format("woff2")`) {
		t.Errorf("uppercase MIME font got %q", css)
	}
	for _, url := range append(notEmbedded("font/woff2"), imageData, "data:application/octet-stream;base64,AAAA") {
		if f := (FontAsset{Family: "Mine", MIME: "font/woff2", DataURL: url}); f.Safe() || FontFaceCSS(f) != "" {
			t.Errorf("%q became %q", url, FontFaceCSS(f))
		}
	}
	if (FontAsset{Family: "  ", DataURL: fontData}).Safe() {
		t.Error("a font without a name is safe")
	}
}

func TestTheNameOfAFontStaysAText(t *testing.T) {
	for name, want := range map[string]string{
		"My Font (1)": `"My Font (1)"`, "Bob's Font": `"Bob's Font"`, "Söhne Mono": `"Söhne Mono"`,
		`a"; } b { c`: `"a\22 ; } b { c"`, "a\nb": `"a\a b"`, `a\`: `"a\5c "`, "</style>": `"\3c /style\3e "`,
	} {
		if css := FontFaceCSS(FontAsset{Family: name, DataURL: fontData}); !strings.Contains(css, "font-family: "+want+"; src:") {
			t.Errorf("%q: got %s", name, css)
		}
	}
}

// Git history (e51eeaf09, dbcee457d) shows banner uploads have always used imageMIMEs with padded
// base64 and gradient banners have always been the single-function BannerPresets.
func TestBannersMatchEveryPresetAndImageUploadEverAccepted(t *testing.T) {
	for _, preset := range BannerPresets() {
		if !preset.Safe() || preset.None() || preset.CSS() != preset.Value {
			t.Errorf("preset %q became %q", preset.Name, preset.CSS())
		}
	}
	for mime := range imageMIMEs {
		if url := "data:" + mime + ";base64,AA=="; ImageBanner(url, "x").CSS() != "url("+url+")" {
			t.Errorf("%s: got %q", mime, ImageBanner(url, "x").CSS())
		}
	}
	if url := "data:IMAGE/PNG;base64,AA=="; ImageBanner(url, "x").CSS() != "url("+url+")" {
		t.Errorf("uppercase image MIME got %q", ImageBanner(url, "x").CSS())
	}
	for _, url := range append(notEmbedded("image/png"), fontData, "linear-gradient(#000, #111)") {
		if b := ImageBanner(url, "x"); !b.None() || b.CSS() != "" {
			t.Errorf("the image %q became %q", url, b.CSS())
		}
	}
	for _, value := range []string{
		"linear-gradient(135deg, #1f2c4d 0%, #3a1f4d 100%)", "radial-gradient(circle at 50% 20%, red, rgba(0, 0, 0, .5))", "Linear-Gradient(to right, red, blue)",
		"repeating-conic-gradient(from -.25turn, hsl(120 50% 50% / 20%) 0 10%, white 0 20%)",
		"linear-gradient(135deg, oklch(0.32 0.08 260), oklab(0.28 -0.02 -0.06))",
	} {
		if b := (Banner{Kind: BannerGradient, Value: value}); b.None() || b.CSS() != value {
			t.Errorf("the gradient %q became %q", value, b.CSS())
		}
	}
	for _, value := range []string{
		"", "red", "none", "linear-gradient", "linear-gradient(", "linear-gradient()", "linear-gradient( )", "linear-gradient(red", "linear-gradient(red))", ")(linear-gradient(red, blue))", "(red)", "x(red)", " linear-gradient(red, blue)",
		"linear-gradient(red, blue);", "linear-gradient(red, blue); color: red", "linear-gradient(red, blue), url(https://example.com/a)", "linear-gradient(red, blue), linear-gradient(red, blue)",
		"linear-gradient(red, linear-gradient(blue, green))", "linear-gradient(red) #000",
		"url(https://example.com/a)", "linear-gradient(url(//a), blue)", "linear-gradient(red, URL(a))", "linear-gradient(rgb(url(a)), blue)", "linear-gradient(rgb(rgb(1)), blue)",
		"image-set(\"a\")", "linear-gradient(image-set(a), blue)", "linear-gradient(var(--x), blue)", "linear-gradient(red, /**/ blue)", "linear-gradient(red\\, blue)", "linear-gradient(\"a\", blue)",
		"linear-gradient(red, blue}", "linear-gradient(red,\nblue)", "linear-gradient(red, blué)", "linear-gradient(" + strings.Repeat("red,", 300) + "red)", imageData,
	} {
		if b := (Banner{Kind: BannerGradient, Value: value}); !b.None() || b.CSS() != "" {
			t.Errorf("the gradient %q became %q", value, b.CSS())
		}
	}
	for _, kind := range []string{"", BannerNone, "video"} {
		if b := (Banner{Kind: kind, Value: imageData}); !b.None() || b.CSS() != "" {
			t.Errorf("the kind %q became %q", kind, b.CSS())
		}
	}
}

func TestThemeColorsAndFontNamesStaySafeAndValid(t *testing.T) {
	for _, color := range []string{
		"#abc", "#123456", "rebeccapurple", "White", "rgba(0, 0, 0, 0.5)",
		"RGB(10 20 30 / 50%)", "hsl(120 50% 50% / 20%)", "oklch(0.6 0.15 240 / 80%)",
	} {
		if !PlainColor(color) {
			t.Errorf("valid color %q was rejected", color)
		}
	}
	for _, color := range []string{
		"", "   ", "url(https://example.com/a.png)", "URL(//a)", "rgb()", "rgb( )",
		"rgb(url(a))", "rgb(0, 0, 0); color: red", "red; background: url(a)", "var(--x)",
		"rgb(0, 0, 0) } body { color: red", "rgb(" + strings.Repeat("1,", 120) + "1)",
	} {
		if PlainColor(color) {
			t.Errorf("unsafe color %q was accepted", color)
		}
	}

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
		t.Errorf("FromJSON kept unsafe colors: %q and %q", read.BgCard, read.Down)
	}
	for _, th := range []Theme{bad, read} {
		for name, value := range th.CSSVars() {
			if strings.Contains(quotedName.ReplaceAllString(value, ""), "url") {
				t.Errorf("%s is %q", name, value)
			}
		}
	}

	for value, want := range map[string]string{
		"Inter":                                "Inter",
		"ui-sans-serif, system-ui, sans-serif": "ui-sans-serif, system-ui, sans-serif",
		"IBM Plex Sans, sans-serif":            "IBM Plex Sans, sans-serif",
		`"Font (1)", 'Other', serif`:           `"Font (1)", 'Other', serif`,
		"My Font (1)":                          `"My Font (1)"`,
		"Bob's Font":                           `"Bob's Font"`,
		`"Font", url(https://a.example)`:       `"\22 Font\22 , url(https://a.example)"`,
		`"</style>"`:                           `"\22 \3c /style\3e \22 "`,
	} {
		th := Default()
		th.FontUI, th.FontDisplay = value, value
		if vars := th.CSSVars(); vars["--font-ui"] != want || vars["--font-display"] != want {
			t.Errorf("%q gives %q and %q, want %q", value, vars["--font-ui"], vars["--font-display"], want)
		}
	}
}

func TestThemeDensityFallsBackToDefaultWhenInvalid(t *testing.T) {
	for _, valid := range []Density{Comfortable, Compact} {
		th := Default()
		th.Density = valid
		if got := th.CSSVars()["--density"]; got != string(valid) {
			t.Errorf("valid density %q became %q", valid, got)
		}
		raw := map[string]string{ThemeKey: `{"density":"` + string(valid) + `"}`}
		if CheckSaved(raw) {
			t.Errorf("CheckSaved modified valid density %q: %v", valid, raw)
		}
	}
	for _, invalid := range []Density{"", "huge", "url(https://example.com/a)"} {
		th := Default()
		th.Density = invalid
		if got := th.CSSVars()["--density"]; got != string(Default().Density) {
			t.Errorf("CSSVars kept invalid density %q as %q", invalid, got)
		}
		data, err := th.ToJSON()
		if err != nil {
			t.Fatal(err)
		}
		read, err := FromJSON(data)
		if err != nil {
			t.Fatal(err)
		}
		if read.Density != Default().Density {
			t.Errorf("FromJSON kept invalid density %q as %q", invalid, read.Density)
		}
		saved := map[string]string{ThemeKey: string(data)}
		if !CheckSaved(saved) || strings.Contains(saved[ThemeKey], "example.com") || !strings.Contains(saved[ThemeKey], `"comfortable"`) {
			t.Errorf("CheckSaved for %q: %q", invalid, saved[ThemeKey])
		}
	}
}

func saved(t *testing.T, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestCheckSavedKeepsValidAndUnreadableAndDropsUnsafe(t *testing.T) {
	good := map[string]string{
		// Formatting and extra fields stay untouched when everything is safe.
		FontsKey:     `[ {"family":"My Font (1)","mime":"font/woff2","dataUrl":"` + fontData + `","more":1} ]`,
		BannerKey:    `{ "kind":"image","value":"` + imageData + `","name":"Hero"}`,
		ThemeKey:     `{ "name":"Mine","accent":"#123456","more":1}`,
		"other":      "url(https://example.com)",
		"cashflux:x": "{",
	}
	got := maps.Clone(good)
	if CheckSaved(got) || !maps.Equal(got, good) {
		t.Errorf("valid values changed: %v", got)
	}

	unreadable := map[string]string{FontsKey: "x", BannerKey: "x", ThemeKey: "dark"}
	got = maps.Clone(unreadable)
	if CheckSaved(got) || !maps.Equal(got, unreadable) {
		t.Errorf("unreadable values changed: %v", got)
	}
	if CheckSaved(nil) {
		t.Error("nil map reported changed")
	}
	none := map[string]string{BannerKey: `{"kind":"none"}`, FontsKey: "[]"}
	if CheckSaved(none) || len(none) != 2 {
		t.Errorf("empty choices changed: %v", none)
	}

	mixed := map[string]string{
		FontsKey:  saved(t, []FontAsset{{Family: "Bad", MIME: "font/woff2", DataURL: "https://example.com/a.woff2"}, {Family: "Good", MIME: "font/woff2", DataURL: fontData}}),
		BannerKey: saved(t, ImageBanner("https://example.com/a.png", "Hero")),
		ThemeKey:  `{"name":"Mine","accent":"#123456","bgCard":"url(https://example.com/a.png)"}`,
	}
	if !CheckSaved(mixed) {
		t.Error("expected CheckSaved to report changes")
	}
	if strings.Contains(mixed[FontsKey], "example.com") || !strings.Contains(mixed[FontsKey], fontData) {
		t.Errorf("fonts: %q", mixed[FontsKey])
	}
	if _, ok := mixed[BannerKey]; ok {
		t.Errorf("banner stayed: %q", mixed[BannerKey])
	}
	if strings.Contains(mixed[ThemeKey], "example.com") || !strings.Contains(mixed[ThemeKey], "#123456") {
		t.Errorf("theme: %q", mixed[ThemeKey])
	}

	onlyBad := map[string]string{
		FontsKey:  saved(t, []FontAsset{{Family: "Bad", DataURL: "https://example.com/a.woff2"}}),
		BannerKey: `{"kind":"none","value":"https://example.com/a.png"}`,
	}
	if !CheckSaved(onlyBad) || len(onlyBad) != 0 {
		t.Errorf("onlyBad left: %v", onlyBad)
	}
	if ReadFonts(mixed[FontsKey])[0].Family != "Good" || !ReadBanner(saved(t, ImageBanner("https://example.com/a.png", "x"))).None() {
		t.Error("ReadFonts/ReadBanner disagreed with CheckSaved")
	}
}

// FuzzNothingButSafeCSS puts any text into every place that ends up in a style sheet or CSS property.
func FuzzNothingButSafeCSS(f *testing.F) {
	for _, text := range append(notEmbedded("font/woff2"), fontData, imageData, "linear-gradient(red, blue)", "linear-gradient(red, url(a))", "a\"b\\c", `"Font", url(https://a.example)`) {
		f.Add(text)
	}
	f.Fuzz(func(t *testing.T, text string) {
		if css := (Banner{Kind: BannerGradient, Value: text}).CSS(); strings.ContainsAny(css, "\"'\\;:{}<>@*\n") || strings.Contains(strings.ToLower(css), "url(") {
			t.Errorf("the gradient %q became %q", text, css)
		}
		if css := ImageBanner(text, "").CSS(); css != "" && (!strings.HasPrefix(css, "url(data:image/") || strings.ContainsAny(css[4:len(css)-1], "\"'\\(){}<>@* \n")) {
			t.Errorf("the image %q became %q", text, css)
		}
		if css := FontFaceCSS(FontAsset{Family: "x", DataURL: text}); css != "" && (strings.Count(css, "url(data:") != 1 || strings.Count(css, ";") != 4 || strings.Count(css, "}") != 1) {
			t.Errorf("the font %q became %q", text, css)
		}
		css, ok := strings.CutPrefix(FontFaceCSS(FontAsset{Family: text, DataURL: fontData}), `@font-face { font-family: "`)
		if name, rest, _ := strings.Cut(css, `"`); ok && (strings.ContainsAny(name, "\n\r\f<>") || !strings.HasPrefix(rest, "; src: url(data:font/woff2;")) {
			t.Errorf("the name %q became %q", text, css)
		}
		th := Default()
		th.BgBase, th.BgCard, th.Accent, th.FontUI, th.FontDisplay, th.Density = text, text, text, text, text, Density(text)
		for k, v := range th.CSSVars() {
			if strings.ContainsAny(v, "\n\r\f<>") {
				t.Errorf("theme var %s for %q became %q", k, text, v)
			}
			// A single CSS string emitted by cssString has quotes only at both ends (internal quotes and
			// backslashes are hex-escaped with trailing spaces) and can never invoke url(...).
			if len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"' && strings.Count(v, `"`) == 2 {
				continue
			}
			unquoted := quotedName.ReplaceAllString(v, "")
			if strings.Contains(strings.ToLower(unquoted), "url(") {
				t.Errorf("theme var %s for %q became %q", k, text, v)
			}
		}
	})
}
