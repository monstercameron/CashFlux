// SPDX-License-Identifier: MIT

package settings_test

import (
	"encoding/json"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/theme"
)

func TestTheStandardLook(t *testing.T) {
	_, api, _ := household(t)
	page := must(t, api.Appearance)
	if !page.Standard || page.Look != (settings.Look{Scale: 100}) || page.Accent != (settings.AccentColours{Light: "#4a3a94", Dark: "#bcaef7"}) || page.Colours.Light.Page != "#e6ede4" || !page.CanEdit {
		t.Errorf("got %+v", page)
	}
	for _, accent := range append(page.Accents, "") {
		look := page.Look
		look.Accent = accent
		checked, err := api.CheckLook(t.Context(), look)
		if err != nil || len(checked) != 10 {
			t.Fatalf("got %+v, %v", checked, err)
		}
		for _, c := range checked {
			if !c.Enough || c.Better != "" {
				t.Errorf("%s: %+v", accent, c)
			}
		}
	}
	if receipt, err := api.SetLook(t.Context(), settings.Look{}); err != nil || receipt.Changed() {
		t.Errorf("an empty look is the standard one: %v", err)
	}
}

// An earlier version saved its green for everybody. Whoever chooses that green gets it all the same.
func TestTheGreenOfAnEarlierVersion(t *testing.T) {
	f, api, _ := household(t)
	accent := func() string { return must(t, api.Appearance).Look.Accent }
	choose := func(colour string) {
		t.Helper()
		look := must(t, api.Appearance).Look
		look.Accent = colour
		if _, err := api.SetLook(t.Context(), look); err != nil {
			t.Fatal(err)
		}
		if got := accent(); got != colour {
			t.Errorf("chose %q and got %q", colour, got)
		}
	}
	f.Store.Write(t, "settingskv", "cashflux:prefs", `{"accent":"#2E8B57"}`)
	if got := accent(); got != "" || !must(t, api.Appearance).Standard {
		t.Errorf("nobody chose %q", got)
	}
	for _, colour := range []string{"#2e8b57", "#3f7fc4", "", "#2e8b57", ""} {
		choose(colour)
	}
	// A look that an earlier version wrote is read with the preferences, where its accent counted.
	f.Store.Write(t, "settingskv", "cashflux:look", `{"accent":"#3f7fc4"}`)
	f.Store.Write(t, "settingskv", "cashflux:prefs", `{"accent":"#2e8b57"}`)
	if got := accent(); got != "" {
		t.Errorf("the earlier version went back to its standard, and this is %q", got)
	}
	f.Store.Write(t, "settingskv", "cashflux:prefs", `{"accent":"#c45a86"}`)
	if got := accent(); got != "#c45a86" {
		t.Errorf("the earlier version chose another colour, and this is %q", got)
	}
}

// The whole look is one stored value, so whatever brings that back brings back everything: the history, a file,
// a copy, another device.
func TestTheLookIsOneValue(t *testing.T) {
	f, api, _ := household(t)
	f.Store.Write(t, "settingskv", "cashflux:prefs", `{"accent":"#c45a86","scale":150,"compact":true,"motion":"off","later":1}`)
	f.Store.Write(t, "settingskv", "cashflux:look", `{"theme":"carbon","corners":"square"}`)
	was := settings.Look{Theme: "carbon", Accent: "#c45a86", Scale: 150, Compact: true, Still: true, Corners: settings.CornersSquare}
	if got := must(t, api.Appearance).Look; got != was {
		t.Fatalf("a look of an earlier version is read as %+v", got)
	}
	before := records(f)
	want := settings.Look{Accent: "#2e8b57", Scale: 110, Corners: settings.CornersRound, Typeface: settings.TypefaceSerif, Own: ownColours()}
	if _, err := api.SetLook(t.Context(), want); err != nil {
		t.Fatal(err)
	}
	after := records(f)
	if before["settingskv"]["cashflux:prefs"] != after["settingskv"]["cashflux:prefs"] {
		t.Error("a part of the look is in the preferences")
	}
	f.Store.Write(t, "settingskv", "cashflux:prefs", `{"accent":"#1f8a94","scale":90}`)
	got := must(t, api.Appearance).Look
	if got.Own == nil || got.Own.Light.Page != "#ffffff" {
		t.Errorf("got %+v", got.Own)
	}
	if got.Own, want.Own = nil, nil; got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func ownColours() *settings.OwnColours {
	return &settings.OwnColours{
		Light: settings.Palette{Page: "#FFFFFF", Panel: "#fff", Text: "#000000", Quiet: "#444444", MoneyIn: "#006400", Wrong: "#8b0000"},
		Dark:  settings.Palette{Page: "#000000", Panel: "#111111", Text: "#ffffff", Quiet: "#bbbbbb", MoneyIn: "#90ee90", Wrong: "#ffa0a0"},
	}
}

func TestOwnColours(t *testing.T) {
	_, api, _ := household(t)
	look := settings.Look{Accent: "#2e8b57", Scale: 100, Own: ownColours(), Typeface: settings.TypefaceSerif}
	checked, err := api.CheckLook(t.Context(), look)
	if err != nil {
		t.Fatal(err)
	}
	if c := checked[0]; c.Field != "text" || c.Dark || c.Tenths != 210 {
		t.Errorf("black on white is 21 to 1: %+v", c)
	}
	if _, err := api.SetLook(t.Context(), look); err != nil {
		t.Fatal(err)
	}
	page := must(t, api.Appearance)
	if page.Standard || page.Look.Own.Light.Panel != "#ffffff" || page.Colours != *page.Look.Own || page.Look.Typeface != settings.TypefaceSerif {
		t.Errorf("got %+v", page.Look)
	}

	look.Own = ownColours()
	look.Own.Light.Quiet = "#999999" // 2.8 on white
	_, err = api.SetLook(t.Context(), look)
	expect(t, "faint", err, "light.quiet: "+settings.ProblemFaint)
	checked, _ = api.CheckLook(t.Context(), look)
	if c := checked[1]; c.Enough || c.Better != "#767676" {
		t.Errorf("the nearest grey is #767676: %+v", c)
	}
	look.Own.Light.Quiet, look.Own.Dark.Page = "#444444", "white"
	_, err = api.SetLook(t.Context(), look)
	expect(t, "no colour", err, "dark.page: "+settings.ProblemColour)
	look.Own.Dark.Page = "#ffffff"
	checked, _ = api.CheckLook(t.Context(), look)
	for _, c := range checked {
		if c.Dark && c.Field == "text" && (c.Enough || c.Better != "") {
			t.Errorf("no lightness can be read on white and on black: %+v", c)
		}
	}
}

func TestLookProblems(t *testing.T) {
	f, api, _ := household(t)
	_, err := api.SetLook(t.Context(), settings.Look{Accent: "green", Scale: 89, Corners: "star", Typeface: "comic"})
	expect(t, "all wrong", err, "accent: "+settings.ProblemColour, "scale: "+settings.ProblemScale, "corners: "+settings.ProblemChoice, "typeface: "+settings.ProblemChoice)
	_, err = api.CheckLook(t.Context(), settings.Look{Accent: "2e8b57"})
	expect(t, "a colour begins with #", err, "accent: "+settings.ProblemColour)
	_, err = api.SetLook(t.Context(), settings.Look{Accent: "#ffff00", Scale: 100})
	expect(t, "yellow", err, "accent: "+settings.ProblemFaint)

	// What an earlier version allowed is no reason to refuse something else.
	f.Store.Write(t, "settingskv", "cashflux:prefs", `{"accent":"#ffff00","scale":75,"motion":"off"}`)
	look := must(t, api.Appearance).Look
	if look.Scale != 75 || !look.Still {
		t.Fatalf("got %+v", look)
	}
	look.Compact, look.Still = true, false
	if _, err := api.SetLook(t.Context(), look); err != nil {
		t.Error(err)
	}
	if look := must(t, api.Appearance).Look; look.Still || !look.Compact || look.Accent != "#ffff00" {
		t.Errorf("got %+v", look)
	}
}

func TestTheThemeOfAnEarlierVersion(t *testing.T) {
	f, api, _ := household(t)
	write := func(change func(*theme.Theme)) {
		was := theme.Default()
		change(&was)
		raw, err := json.Marshal(was)
		if err != nil {
			t.Fatal(err)
		}
		f.Store.Write(t, "settingskv", "cashflux:theme", string(raw))
	}
	write(func(was *theme.Theme) { was.Radius = 2 })
	if look := must(t, api.Appearance).Look; look.Own != nil || look.Corners != settings.CornersSquare {
		t.Errorf("a ready-made theme is no wish for its colours: %+v", look)
	}
	write(func(was *theme.Theme) { was.Radius, was.Text = 24, "#fff" })
	look := must(t, api.Appearance).Look
	if look.Own == nil || look.Own.Dark.Text != "#ffffff" || look.Own.Light.Page != "#e6ede4" || look.Corners != settings.CornersRound {
		t.Errorf("got %+v", look)
	}
	write(func(was *theme.Theme) {
		was.BgBase, was.BgCard, was.Text, was.TextDim, was.Up, was.Down = "#ffffff", "#f6f9f3", "#16261f", "#45584e", "#1c6640", "#b3261e"
	})
	look = must(t, api.Appearance).Look
	if look.Own == nil || look.Own.Light.Page != "#ffffff" || look.Own.Dark.Page != "#18231e" {
		t.Errorf("got %+v", look)
	}
	f.Store.Write(t, "settingskv", "cashflux:theme", "{")
	if look := must(t, api.Appearance).Look; look.Own != nil {
		t.Errorf("got %+v", look)
	}
}

func TestPagesOfTheMenu(t *testing.T) {
	f, api, _ := household(t)
	f.Store.Write(t, "appkv", "cashflux:hidden-modules", `{"/debt":true,"/p/mine":true}`)
	hidden := func() (out []string) {
		for _, page := range must(t, api.Appearance).Pages {
			if page.Hidden {
				out = append(out, page.ID)
			}
		}
		return out
	}
	if got := hidden(); len(got) != 1 || got[0] != "debt" {
		t.Errorf("got %v", got)
	}
	if _, err := api.SetPageHidden(t.Context(), "debt", false); err != nil || hidden() != nil {
		t.Errorf("got %v, %v", hidden(), err)
	}
	if got := f.Store.Dump()["appkv"]["cashflux:hidden-modules"]; got != `"{\"/p/mine\":true}"` {
		t.Errorf("another page came back: %s", got)
	}
	for _, id := range []string{"settings", "dashboard", "nope"} {
		_, err := api.SetPageHidden(t.Context(), id, true)
		expect(t, id, err, "pageID: "+settings.ProblemPage)
	}
}

func TestHostileLookFileRejectedAndDamagedLookClamped(t *testing.T) {
	f, api, _ := household(t)
	none := func(string) string { return "" }
	for name, raw := range map[string]string{
		"huge scale":      `{"scale":999999}`,
		"tiny scale":      `{"scale":1}`,
		"scale below 90":  `{"scale":89}`,
		"scale above 200": `{"scale":201}`,
		"black on black":  `{"scale":100,"own":{"light":{"page":"#000000","panel":"#000000","text":"#000000","quiet":"#000000","moneyIn":"#000000","wrong":"#000000"},"dark":{"page":"#000000","panel":"#000000","text":"#000000","quiet":"#000000","moneyIn":"#000000","wrong":"#000000"}}}`,
		"white on white":  `{"scale":100,"own":{"light":{"page":"#ffffff","panel":"#ffffff","text":"#ffffff","quiet":"#ffffff","moneyIn":"#ffffff","wrong":"#ffffff"},"dark":{"page":"#000000","panel":"#111111","text":"#ffffff","quiet":"#bbbbbb","moneyIn":"#90ee90","wrong":"#ffa0a0"}}}`,
		"faint accent":    `{"scale":100,"accent":"#ffff00"}`,
		"bad accent":      `{"scale":100,"accent":"not-a-color"}`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := settings.LookFromFile(raw, "", none); err == nil {
				t.Errorf("LookFromFile(%s) succeeded, want error", raw)
			}
		})
	}

	// Damaged cashflux:look already stored in the dataset must never return out-of-range scale or unreadable own palette.
	f.Store.Write(t, "settingskv", "cashflux:look", `{"scale":999999,"own":{"light":{"page":"#ffffff","panel":"#ffffff","text":"#ffffff","quiet":"#ffffff","moneyIn":"#ffffff","wrong":"#ffffff"},"dark":{"page":"#000000","panel":"#000000","text":"#000000","quiet":"#000000","moneyIn":"#000000","wrong":"#000000"}}}`)
	got := must(t, api.Appearance).Look
	if got.Scale != 100 {
		t.Errorf("damaged scale = %d, want 100", got.Scale)
	}
	if got.Own != nil {
		t.Errorf("damaged unreadable own palette kept: %+v", got.Own)
	}
	f.Store.Write(t, "settingskv", "cashflux:look", `{"scale":-5,"accent":"not-a-color"}`)
	got = must(t, api.Appearance).Look
	if got.Scale != 100 || got.Accent != "" {
		t.Errorf("damaged negative scale/accent = %+v, want scale 100 and empty accent", got)
	}
}
