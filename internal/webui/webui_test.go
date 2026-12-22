// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"io"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func sample(t *testing.T, o Options) *app.App {
	t.Helper()
	state, err := appstate.New(io.Discard, true)
	if err != nil {
		t.Fatal(err)
	}
	commits := design.NewCommits()
	host, err := apphost.New(state, apphost.Options{Observers: []kernel.Observer{commits}})
	if err != nil {
		t.Fatal(err)
	}
	o.Translate = func(key string, _ ...any) string { return key }
	return New(host, commits, o)
}

func TestEveryAddressRenders(t *testing.T) {
	a := sample(t, Options{})
	for _, p := range pages(&apphost.Host{}) {
		res := testkit.RenderSSR(t, a, p.path)
		if res.Status != 200 || strings.Count(res.HTML, "<h1") != 1 || strings.Contains(res.HTML, "web.nav.") {
			t.Errorf("%s: status %d, %d h1, missing copy: %v", p.path, res.Status, strings.Count(res.HTML, "<h1"), strings.Contains(res.HTML, "web."))
		}
	}
	title := func(path string) string {
		_, after, _ := strings.Cut(testkit.RenderSSR(t, a, path).HTML, "<h1")
		title, _, _ := strings.Cut(after, "</h1>")
		return title
	}
	for old, target := range moved {
		if got, want := title(old), title(target); got != want {
			t.Errorf("%s leads to %q, want %q", old, got, want)
		}
	}
	if res := testkit.RenderSSR(t, a, "/nowhere"); !strings.Contains(res.HTML, "There is no page here") {
		t.Error("an unknown address has no page of its own")
	}
}
