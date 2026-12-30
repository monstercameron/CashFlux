// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package settings_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"
	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/language"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/settings"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// Opening a currency drawer or the add-rate currency picker and switching language live
// must update the currency heading and option labels to the new language.
func TestCurrencyDrawerTitleUpdatesOnLiveLanguageSwitch(t *testing.T) {
	prevLang := design.Language()
	t.Cleanup(func() { design.SetLanguage(prevLang) })

	esTexts, err := language.Read("es")
	if err != nil {
		t.Fatal(err)
	}
	bundle := design.Bundle(page.Copy)
	bundle.AddCatalog("es", esTexts.Catalog())

	commits := design.NewCommits()
	started := rx.New(false)
	var capturedCtx context.Context
	rt := &design.Runtime{Commits: commits.Version()}
	window := observers.NewMocks()
	window.SetMediaQuery(ds.BelowMD, false)
	draw := page.Page(page.WholeExample())

	mux := router.New()
	mux.Layout(func(ctx context.Context, _ *router.Context, outlet h.Node) h.Node {
		capturedCtx = ctx
		return h.Div(h.If(started.Get, func(ctx context.Context) h.Node { return outlet }), h.Div(h.ID("modal-root")))
	}, func(mux *router.Mux) {
		mux.Handle("/settings", func(ctx context.Context, rc *router.Context) h.Node {
			return draw(observers.WithMocks(ctx, window), rc)
		})
	})

	design.SetLanguage("en")
	ui := app.New(mux,
		app.WithI18n(i18n.Config{DefaultLocale: "en", Supported: []string{"en", "es"}, Bundle: bundle}),
		app.WithSetup(func(ctx context.Context) context.Context { return design.Provide(ctx, rt) }),
	)
	env := testkit.New(t, testkit.WithApp(ui))
	env.SetReducedMotion(true)
	dom := env.HydrateSSR("/settings?view=currencies&open=GBP")
	started.Set(true)

	waitFor := func(want string) string {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			dom.Flush()
			txt := webuitest.PlainText(dom.Text())
			if strings.Contains(txt, want) {
				return txt
			}
			time.Sleep(10 * time.Millisecond)
		}
		dom.Flush()
		return webuitest.PlainText(dom.Text())
	}

	if got := waitFor("British Pound (GBP)"); !strings.Contains(got, "British Pound (GBP)") {
		t.Fatalf("expected English drawer title before switch, got: %s", got)
	}

	design.SetLanguage("es")
	i18n.SetLocale(capturedCtx, "es")
	commits.Version().Update(func(n uint64) uint64 { return n + 1 })

	got := waitFor("Libra esterlina (GBP)")
	dialogs := dom.QueryAll(`[role="dialog"]`)
	if len(dialogs) == 0 {
		t.Fatalf("currency drawer disappeared after live switch; text=%s", got)
	}
	dlgText := webuitest.PlainText(dialogs[0].Text())
	if !strings.Contains(dlgText, "Libra esterlina (GBP)") {
		t.Errorf("currency drawer title stayed in English after live language switch: %q", dlgText)
	}
}
