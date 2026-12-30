// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"regexp"
	"strings"
	"testing"
)

// rawKey is a text that was not found, which is then shown as its key.
var rawKey = regexp.MustCompile(`\b(web|wg)(\.[a-zA-Z0-9_-]+){2,}\b`)

// A mistyped or old word in an address shows the page as without it, and never the name of a missing text.
func TestAWordNobodyKnowsShowsNoRawKey(t *testing.T) {
	c := atNoon(t)
	words := "view=zzz&by=zzz&kind=zzz&sort=zzz&state=zzz&group=zzz&against=zzz&member=zzz&time=zzz&month=zzz&year=zzz&months=zzz&from=zzz&to=zzz&bank=zzz&account=zzz&category=zzz&budget=zzz&source=zzz&flow=zzz&order=zzz&range=zzz&start=zzz&period=zzz&days=zzz&day=zzz"
	seen := map[string]bool{}
	for _, addresses := range alwaysOpen {
		for _, address := range addresses {
			path, _, _ := strings.Cut(address, "?")
			for _, at := range []string{path + "?" + words, path + "?open=zzz", path + "?edit=zzz"} {
				if seen[at] {
					continue
				}
				seen[at] = true
				if raw := rawKey.FindString(c.open(t, at, "en").said()); raw != "" {
					t.Errorf("%s shows %q", at[:min(len(at), 40)], raw)
				}
			}
		}
	}
	for _, view := range []string{"/reports?view=full&by=zzz", "/reports?view=tax&by=zzz", "/debt?view=loans&sort=zzz", "/debt?view=credit&sort=zzz", "/planning?view=purchase&month=zzz", "/recurring?view=all&kind=zzz", "/budgets?view=year&by=zzz"} {
		if raw := rawKey.FindString(c.open(t, view, "en").said()); raw != "" {
			t.Errorf("%s shows %q", view, raw)
		}
	}
}
