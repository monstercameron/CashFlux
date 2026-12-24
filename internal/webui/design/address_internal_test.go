// SPDX-License-Identifier: MIT

package design

import (
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/router"
)

// A record that opens over its page must not send the page back to its top, whether its link names
// the page or only the change of the query.
func TestALinkToTheSamePageKeepsTheScrollPosition(t *testing.T) {
	at := router.Location{Path: "/transactions", RawQuery: "month=2026-12"}
	for href, want := range map[string]bool{
		"?open=food":                    true,
		"/transactions":                 true,
		"/transactions?categorize=food": true,
		"/transactions/more":            false,
		"/budgets?open=food":            false,
	} {
		if got := samePage(at, addressOf(at, href)); got != want {
			t.Errorf("samePage(%q) = %v, want %v", href, got, want)
		}
	}
}
