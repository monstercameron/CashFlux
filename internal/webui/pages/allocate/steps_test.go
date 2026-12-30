// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package allocate_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// folded returns the text of the page without what is in its folded lists, and that by itself.
func folded(s *webuitest.Screen) (page, inside string) {
	page = s.Text()
	for _, details := range s.QueryAll("details") {
		all := webuitest.PlainText(details.Text())
		for _, summary := range s.QueryAll("summary") {
			if name := webuitest.PlainText(summary.Text()); strings.HasPrefix(all, name) && (strings.HasPrefix(name, "All places") || strings.HasPrefix(name, "Left out")) {
				page = strings.Replace(page, all, name, 1)
				inside += strings.TrimPrefix(all, name)
			}
		}
	}
	return page, inside
}

// TestThePageIsDrawnInSteps shows that the question and the button to share out are there before the places
// and the rules are drawn, so that a tap does not wait for all of it, and that nothing is missing at the end.
// Only the folded lists stay empty until somebody opens them. That works in a browser alone, because the
// Disclosure of Widgets cannot tell elsewhere that it was opened.
func TestThePageIsDrawnInSteps(t *testing.T) {
	const address, last = "/allocate?amount=500.00", "How it is shared"
	whole := webuitest.New(t)
	s := open(t, whole, newFake(whole), address)
	s.WaitFor("the rules", has(s, last))
	want, inside := folded(s)
	if !strings.Contains(inside, "Costs you 22% a year") || !strings.Contains(inside, "Locked until") {
		t.Fatalf("the folded lists are not where this test looks: %q", inside)
	}

	app := webuitest.New(t)
	app.InSteps = true
	s = open(t, app, newFake(app), address)
	s.WaitFor("the button", has(s, "Share out $500"))
	if strings.Contains(s.Text(), last) {
		t.Fatalf("everything was drawn at once:\n%s", s.Text())
	}
	s.Rest()
	s.WaitFor("the same page as without steps", func() bool { return s.Text() == want })
}
