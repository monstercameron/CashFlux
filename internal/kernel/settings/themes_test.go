// SPDX-License-Identifier: MIT

package settings_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// Every theme can be read, also as a link, and brings its own colours until the household has some.
func TestThemes(t *testing.T) {
	_, api, _ := household(t)
	all := must(t, api.Appearance).Themes
	if len(all) != 6 || all[0].ID != "" || all[0].Colours != must(t, api.Appearance).Colours {
		t.Fatalf("CashFlux's own comes first: %+v", all)
	}
	seen := map[settings.OwnColours]string{}
	for _, theme := range all {
		if other, twice := seen[theme.Colours]; twice {
			t.Errorf("%q looks like %q", theme.ID, other)
		}
		seen[theme.Colours] = theme.ID
		look := settings.Look{Theme: theme.ID, Scale: 100}
		if _, err := api.SetLook(t.Context(), look); err != nil {
			t.Fatalf("%s: %v", theme.ID, err)
		}
		page := must(t, api.Appearance)
		if page.Look != look || page.Colours != theme.Colours || page.Accent != theme.Accent || page.Standard != (theme.ID == "") {
			t.Errorf("%s: got %+v", theme.ID, page)
		}
		// As a quiet text it needs as much contrast as a link.
		links := theme.Colours
		links.Light.Quiet, links.Dark.Quiet = theme.Accent.Light, theme.Accent.Dark
		asLinks := look
		asLinks.Own = &links
		for _, checked := range []settings.Look{look, asLinks} {
			found, err := api.CheckLook(t.Context(), checked)
			if err != nil {
				t.Fatal(err)
			}
			for _, c := range found {
				if !c.Enough {
					t.Errorf("%s: %+v", theme.ID, c)
				}
			}
		}
		if len(page.Accents) < 3 {
			t.Errorf("%s offers only %v", theme.ID, page.Accents)
		}
		for _, accent := range page.Accents {
			look.Accent = accent
			if _, err := api.SetLook(t.Context(), look); err != nil {
				t.Errorf("%s offers %s, but: %v", theme.ID, accent, err)
			}
		}
	}
}

func TestThemesAndOwnColours(t *testing.T) {
	f, api, _ := household(t)
	look := settings.Look{Theme: "vault", Scale: 100, Own: ownColours()}
	if _, err := api.SetLook(t.Context(), look); err != nil {
		t.Fatal(err)
	}
	if page := must(t, api.Appearance); page.Colours != *page.Look.Own || page.Accent != (settings.AccentColours{Light: "#6d4b06", Dark: "#e6bd62"}) {
		t.Errorf("the household's own colours stand on the accent of the theme: %+v", page)
	}
	_, err := api.SetLook(t.Context(), settings.Look{Theme: "neon", Scale: 100})
	expect(t, "no theme", err, "theme: "+settings.ProblemChoice)
	// A theme that a later version brings is not there yet.
	f.Store.Write(t, "settingskv", "cashflux:look", `{"theme":"neon","corners":"round"}`)
	if got := must(t, api.Appearance).Look; got.Theme != "" || got.Corners != settings.CornersRound {
		t.Errorf("got %+v", got)
	}
}
