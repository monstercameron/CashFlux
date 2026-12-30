// SPDX-License-Identifier: MIT

package design

import (
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/css"
)

// R7B-6-8: with letters twice as large on a phone the margins follow the screen and not the letters, for the
// letters of the browser as well as for the text size of the household. Nothing of it may reach a screen with
// normal letters: 320 px is 20rem there.
func TestLargeTextLeavesRoomForWords(t *testing.T) {
	squeeze := func(rules []css.GlobalRule) string {
		return strings.ReplaceAll(css.RenderGlobalCSS(rules), " ", "")
	}
	for _, c := range []struct {
		name, sheet, query string
	}{
		{"letters of the browser", squeeze(oneLook()), "(max-width:14rem)"},
		{"text size 200%", squeeze(LargeTextRules(200)), "(max-width:28rem)"},
		{"text size 175%", squeeze(LargeTextRules(175)), "(max-width:24.5rem)"},
	} {
		for _, want := range []string{
			":root{--fw-gutter-site:min(1rem,4vw);--fw-space-lg:min(1.5rem,6vw);--fw-space-md:min(1rem,4vw);--fw-space-sm:min(0.625rem,2.5vw)}",
			"[data-notice]>span:not(:first-child){flex:11100%;min-inline-size:0}",
			"[data-name-beside]{grid-template-columns:minmax(0,1fr)}",
			"[data-dock]{flex-direction:column;align-items:stretch}",
			"[data-dock]>div{flex:00auto}",
			"[data-answer]>p:first-of-type{font-size:min(clamp(1.5rem,1.1rem+1.8vw,2.25rem),14vw)}",
			"[data-page]>header>[data-actions]{flex-wrap:wrap}",
		} {
			if want = "@media" + c.query + "{" + want; !strings.Contains(c.sheet, want) {
				t.Errorf("%s: missing %s in:\n%s", c.name, want, c.sheet)
			}
		}
	}
	if normal := squeeze(oneLook()) + squeeze(dockRules()); strings.Contains(normal, "20rem){[data-dock]{flex-direction") || strings.Contains(normal, "20rem){[data-notice]") {
		t.Error("a rule for large letters reaches 320 px with normal letters")
	}
	if !strings.Contains(narrowButtons, ":not([data-dock] *)") {
		t.Error("the buttons of the dock lose their own rule, which never breaks a word")
	}
	// At 320 px the headings of the groups and "Open Checking" stood 13 px further in than everything around them.
	for _, words := range []string{`:not([data-control="heading"])`, ":not([data-text-link])"} {
		if !strings.Contains(narrowButtons, words) {
			t.Errorf("what looks like words gets the room of a button: %s is missing", words)
		}
	}
}
