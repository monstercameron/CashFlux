// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"maps"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/prefs"
)

// speak changes the language of a household, as somebody does under Settings.
func (c *lived) speak(tb testing.TB, tongue string) {
	tb.Helper()
	if _, err := c.host.Settings.SetLanguage(tb.Context(), tongue); err != nil {
		tb.Fatal(err)
	}
}

// settingsViews are the parts of Settings, one of which is where the language is chosen.
var settingsViews = map[string][]string{"rest": {
	"/settings?view=alerts", "/settings?view=appearance", "/settings?view=ai", "/settings?view=data", "/settings?view=erase", "/settings?view=fields", "/settings?view=cloud", "/settings?view=vault", "/settings?view=workspaces",
}}

// writesTheFormat are the drawers that show how a day has to stand in what somebody pastes.
var writesTheFormat = map[string]bool{"/investments?open=index": true}

// Whatever is open has all its words in a language, and its days in a style, that are chosen meanwhile, as if it was
// opened in them.
func TestEveryDrawerSpeaksTheNewLanguage(t *testing.T) {
	parts := maps.Clone(layers)
	for part, addresses := range alwaysOpen {
		for _, address := range append(addresses, settingsViews[part]...) {
			if over := strings.Contains(address, "open="); !over { // the drawers are among the layers
				parts[part+" pages"] = append(parts[part+" pages"], layer{address: address, page: true})
			}
		}
	}
	for part, all := range parts {
		t.Run(part, func(t *testing.T) {
			open, households := windows(t, all)
			for _, now := range []struct {
				tongue string
				style  prefs.DateStyle
			}{{"es", prefs.DateEU}, {"en", prefs.DateISO}} {
				tongue := now.tongue
				for _, c := range households {
					c.speak(t, tongue)
					c.setDates(t, now.style)
				}
				for _, one := range open {
					one.screen.settle()
					if !writesTheFormat[one.address] {
						one.screen.daysAre(t, one.String()+" in "+tongue, now.style)
					}
				}
				for _, one := range open {
					if tongue != "en" && len(one.steps) > 0 { // the steps press what is written in English
						continue
					}
					fresh := one.books.open(t, one.address, tongue)
					for _, step := range one.steps {
						step(fresh)
					}
					if was, want := one.screen.said()+one.screen.holds(), fresh.said()+fresh.holds(); was != want {
						t.Errorf("%s, open while the language became %s:\n%s", one, tongue, differs(was, want))
					}
				}
			}
		})
	}
}
