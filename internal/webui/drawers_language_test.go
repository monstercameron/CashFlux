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

// writesIn changes the language and the style of days of a household, right after each other, and returns when its
// windows are at rest. The app has one language and one style for everything it writes, because it has one window. When
// several households are open in a test, the next one must not change them while a window of this one still writes: it
// would write in the style that the next household had before, and nothing would tell it to write again.
func (c *lived) writesIn(t *testing.T, tongue string, style prefs.DateStyle, open []*window) {
	t.Helper()
	c.speak(t, tongue)
	c.setDates(t, style)
	var own []*livedScreen
	for _, one := range open {
		if one.books == c {
			own = append(own, one.screen)
		}
	}
	settleAll(own)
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
					c.writesIn(t, tongue, now.style, open)
				}
				for _, one := range open {
					if !writesTheFormat[one.address] {
						one.screen.daysAre(t, one.String()+" in "+tongue, now.style)
					}
				}
				for _, one := range open {
					if tongue != "en" && len(one.steps) > 0 { // the steps press what is written in English
						continue
					}
					var want string
					briefly(t, func(tb testing.TB) {
						fresh := one.books.open(tb, one.address, tongue)
						for _, step := range one.steps {
							step(fresh)
						}
						want = fresh.said() + fresh.holds()
					})
					if was := one.screen.said() + one.screen.holds(); was != want {
						t.Errorf("%s, open while the language became %s:\n%s", one, tongue, differs(was, want))
					}
				}
			}
		})
	}
}
