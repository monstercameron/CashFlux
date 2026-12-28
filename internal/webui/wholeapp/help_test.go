// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package wholeapp

import (
	"html"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/webui/pages/help"
)

var linkTo = regexp.MustCompile(`<a\b[^>]*?href="(/[^"]*)"`)

// An answer in Help links to the place it is about, which says something else than that it is gone.
func TestTheAnswersInHelpLeadSomewhere(t *testing.T) {
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.Local)
	records, err := store.SampleHousehold(now)
	if err != nil {
		t.Fatal(err)
	}
	a := newApp(t, records, now)
	tried := map[string]bool{}
	for key := range help.Copy.Messages {
		question, isOne := strings.CutSuffix(strings.TrimPrefix(key, "web.help."), ".q")
		if !isOne {
			continue
		}
		for _, link := range linkTo.FindAllStringSubmatch(a.open(t, "/help?open="+question).source, -1) {
			address := html.UnescapeString(link[1])
			if tried[address] {
				continue
			}
			tried[address] = true
			says := a.open(t, address).says()
			for _, nothing := range []string{"This no longer exists", "There is no page here"} {
				if strings.Contains(says, nothing) {
					t.Errorf("Help, %q: %s says %q", question, address, nothing)
				}
			}
		}
	}
	if !tried["/settings?view=data"] {
		t.Errorf("the links of the answers were not found among %d", len(tried))
	}
}
