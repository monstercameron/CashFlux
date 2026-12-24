// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"regexp"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/webui/pages/accounts"
	"github.com/monstercameron/CashFlux/internal/webui/pages/settings"
)

var navigation = regexp.MustCompile(`(?s)<nav.*?</nav>`)

// The bottom bar and the menu each mark the page that is shown, and nothing else.
func TestAtMostOneEntryIsCurrent(t *testing.T) {
	a := sample(t, Options{})
	bars := 0
	for _, p := range pages(&apphost.Host{}, accounts.Device{}, settings.Device{}, false, false) {
		for _, address := range []string{p.path, p.path + "?open=new"} {
			for _, nav := range navigation.FindAllString(testkit.RenderSSR(t, a, address).HTML, -1) {
				bars++
				if n := strings.Count(nav, `aria-current="page"`); n > 1 {
					t.Errorf("%s: %d entries are current", address, n)
				}
			}
		}
	}
	if bars == 0 {
		t.Error("there is no navigation to look at")
	}
}

func TestAnUnknownAddressIsInsideTheShell(t *testing.T) {
	res := testkit.RenderSSR(t, sample(t, Options{}), "/nowhere")
	for _, want := range []string{"<main", "<nav", `href="/budgets"`, "There is no page here"} {
		if !strings.Contains(res.HTML, want) {
			t.Errorf("%s is missing", want)
		}
	}
	if n := strings.Count(res.HTML, "<h1"); n != 1 {
		t.Errorf("%d first headings", n)
	}
}
