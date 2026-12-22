// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package plans_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/webui/pages/plans"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func open(t *testing.T) *webuitest.Screen {
	t.Helper()
	s := webuitest.New(t).Open(t, "/plans", "/plans", plans.Page(), plans.Copy)
	s.WaitFor("the answer", func() bool {
		return strings.Contains(s.Text(), "CashFlux costs $0 on this device, forever. Cloud, an optional add-on, is not available yet.")
	})
	return s
}

func TestBothPlansWithTheirPrices(t *testing.T) {
	s := open(t)
	if s.Title() != "Plans" {
		t.Errorf("title %q", s.Title())
	}
	for _, text := range []string{"Free, always", "$0 forever", "Cloud, optional add-on", "$34.99/year", "or $3.99/month, billed monthly", "Cloud is not available yet."} {
		if !strings.Contains(s.Text(), text) {
			t.Errorf("the page does not say %q", text)
		}
	}
	if got := len(s.QueryAll("h2")); got != 2 {
		t.Errorf("%d headings for 2 plans", got)
	}
	if link := s.Find("link", "Cloud settings"); link == nil {
		t.Error("no way to the settings of Cloud")
	} else if href, _ := link.Attr("href"); href != "/settings?view=cloud" {
		t.Errorf("the settings of Cloud are at %q", href)
	}
}

// Until #636 to #640 are settled Cloud cannot be bought, has no trial and does less than the old
// page said.
func TestPromisesOnlyWhatIsThere(t *testing.T) {
	s := open(t)
	if len(s.QueryAll("button")) > 0 {
		t.Error("the page has a button, but there is nothing to buy")
	}
	page := strings.ToLower(s.Text())
	for _, promise := range []string{"trial", "backup", "bundled", "cancel anytime", "end-to-end"} {
		if strings.Contains(page, promise) {
			t.Errorf("the page promises %q", promise)
		}
	}
}

// What a plan includes is a promise too, so no line of the wording may go missing on the page (#492).
func TestEveryMessageIsShown(t *testing.T) {
	s := open(t)
	shown := s.Text()
	for _, named := range s.QueryAll("[aria-label]") {
		label, _ := named.Attr("aria-label")
		shown += "\n" + label
	}
	prices := regexp.MustCompile(`\{[^}]*\}`)
	for key, message := range plans.Copy.Messages {
		for _, part := range prices.Split(message, -1) {
			if !strings.Contains(shown, strings.TrimSpace(part)) {
				t.Errorf("%s is not on the page: %q", key, part)
			}
		}
	}
}
