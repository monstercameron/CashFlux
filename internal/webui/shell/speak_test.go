// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package shell_test

import (
	"context"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/storage"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/pages"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/shell"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

type noDevice struct{ settings.Host }

func (noDevice) Guard(settings.Guard) {}

// speaking opens the app with a loader for languages. The page says which language the browser keeps for the
// page that opens the app; kept is what it had before.
func speaking(t *testing.T, kept string, load func(context.Context, string) error) (*webuitest.App, *webuitest.Screen, settings.API) {
	t.Helper()
	spoken := design.Language()
	t.Cleanup(func() { design.SetLanguage(spoken) })
	design.SetLanguage("en")
	app := webuitest.New(t)
	kerneltest.Seed(t, app.Fixture, kernel.Members, ana)
	area := settings.NewWithHost(app.Kernel, noDevice{})
	layout := shell.Frame(shell.Areas{Household: household.New(app.Kernel, new(household.Memory), app.Tell), Pages: pages.New(app.Kernel), Settings: area, LoadLanguage: load})
	page := func(ctx context.Context, rc *router.Context) h.Node {
		browser := storage.LocalSignal(ctx, "cashflux.lang", "", storage.WithCodec(storage.StringCodec))
		if kept != "" {
			browser.Set(kept)
		}
		return layout(ctx, rc, h.Main(h.H1(h.T("A page")), h.Text(func(t *rx.Track) string { return "keeps " + browser.Get(t) + "." })))
	}
	return app, app.Open(t, "/", "/", page, shell.Copy), area
}

// A language comes from the network. Whoever takes the choice back before it is there keeps the old one.
func TestALanguageThatWasTakenBackDoesNotComeLater(t *testing.T) {
	asked, there, came := make(chan struct{}, 9), make(chan struct{}), make(chan struct{}, 9)
	app, s, area := speaking(t, "", func(context.Context, string) error {
		asked <- struct{}{}
		<-there
		defer func() { came <- struct{}{} }()
		return nil
	})
	receipt, err := area.SetLanguage(t.Context(), "es")
	if err != nil {
		t.Fatal(err)
	}
	s.WaitFor("the app to ask for Spanish", func() bool { return len(asked) > 0 })
	if _, err := app.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	s.WaitFor("the page to hear of it", has(s, "keeps en."))
	close(there)
	s.WaitFor("Spanish to arrive", func() bool { return len(came) > 0 })
	for range 50 {
		s.Flush()
		if got := design.Language(); got != "en" {
			t.Fatalf("the household chose English, and the app speaks %q", got)
		}
	}
	if !has(s, "keeps en.")() {
		t.Errorf("the browser keeps another language: %s", s.Text())
	}
}

// The copy for the page that opens the app also follows a language that changed while the app was closed.
func TestTheBrowserKeepsTheLanguageOfTheHousehold(t *testing.T) {
	_, s, _ := speaking(t, "es", nil)
	s.WaitFor("the copy to follow", has(s, "keeps en."))
}
