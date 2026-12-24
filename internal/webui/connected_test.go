// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"io"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/pages/accounts"
	"github.com/monstercameron/CashFlux/internal/webui/pages/settings"
	"github.com/monstercameron/CashFlux/internal/webui/shell"
)

// Every address leads to its page on the real records, as cmd/cashflux-web puts it together. A page
// that is nil is replaced by "This page is being rebuilt" without a word to anybody, and one on
// examples only says so to who looks at it.
func TestEveryPageIsConnected(t *testing.T) {
	state, err := appstate.New(io.Discard, true)
	if err != nil {
		t.Fatal(err)
	}
	commits := design.NewCommits()
	observers := []kernel.Observer{commits}
	host, err := apphost.New(state, apphost.Options{Observers: observers, Settings: device.New(state, device.Options{Observers: observers})})
	if err != nil {
		t.Fatal(err)
	}
	own, err := host.Pages.List(t.Context())
	if err != nil || len(own.Pages) == 0 {
		t.Fatalf("the example household has no page of its own: %v", err)
	}
	// The kernel has no assistant yet (#393). Once it has one, its page has to be there too.
	waits := map[string]bool{"assistant": host.Assistant == nil}
	a := New(host, commits, Options{Specimen: true, Translate: func(key string, _ ...any) string { return key }})
	for _, p := range pages(host, accounts.Device{}, settings.Device{}, false, false) {
		if waits[p.id] {
			continue
		}
		if p.page == nil {
			t.Errorf("%s has no page on the real records", p.path)
			continue
		}
		addresses := []string{p.path}
		if strings.Contains(p.path, "{slug}") {
			addresses = nil
			for _, one := range own.Pages {
				addresses = append(addresses, strings.Replace(p.path, "{slug}", one.Slug, 1))
			}
		}
		for _, address := range addresses {
			html := testkit.RenderSSR(t, a, address).HTML
			for _, key := range []string{"web.soon.title", "web.example.text"} {
				if words := shell.Copy.Messages[key]; words == "" || strings.Contains(html, words) {
					t.Errorf("%s says %q (%s)", address, words, key)
				}
			}
		}
	}
}
