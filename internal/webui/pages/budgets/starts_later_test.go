// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package budgets_test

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

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/language"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/budgets"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// Report R7-S8-6: when only January budgets exist and today is December, Budgets says
// when they start, keeps month arrows visible, links to January, and offers "Start them now".
func TestBudgetsPageShowsFutureStartWithLinkAndStartNow(t *testing.T) {
	app := webuitest.New(t)
	f := app.Fixture
	dec27 := time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC)
	jan1 := time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC)
	f.Clock.Set(dec27)

	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "groceries", Name: "Groceries", Kind: domain.KindExpense},
	)
	api := budgets.New(f.Kernel)
	if _, err := api.Add(t.Context(), budgets.Draft{
		ID: "b-groc", Name: "Groceries", CategoryIDs: []string{"groceries"},
		OwnerID: budgets.Shared, Period: budgets.Monthly, Amount: usd(40000), Day: jan1,
	}); err != nil {
		t.Fatal(err)
	}

	s := open(t, app, api, "/budgets")
	s.WaitFor("future start empty state", has(s, "Your budgets start on", "Open January 2027", "Start them now", "December 2026"))
	if href, _ := s.Find("link", "Open January 2027").Attr("href"); href != "/budgets?month=2027-01" {
		t.Errorf("Open January 2027 href = %q, want /budgets?month=2027-01", href)
	}

	s.Press("button", "Start them now")
	s.WaitFor("groceries active in December", has(s, "Groceries", "$400.00"))
}

// Future-start empty state must keep the Spanish article ("el 1 ene 2027"), never say
// "start on tomorrow" on Dec 31, and update its formatted date and month on live language switch.
func TestBudgetsFutureStartDateAndLiveLanguageSwitch(t *testing.T) {
	prevLang := design.Language()
	t.Cleanup(func() { design.SetLanguage(prevLang) })

	f := kerneltest.New(t)
	dec31 := time.Date(2026, time.December, 31, 12, 0, 0, 0, time.UTC)
	jan1 := time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC)
	f.Clock.Set(dec31)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "groceries", Name: "Groceries", Kind: domain.KindExpense},
	)
	api := budgets.New(f.Kernel)
	if _, err := api.Add(t.Context(), budgets.Draft{
		ID: "b-groc", Name: "Groceries", CategoryIDs: []string{"groceries"},
		OwnerID: budgets.Shared, Period: budgets.Monthly, Amount: usd(40000), Day: jan1,
	}); err != nil {
		t.Fatal(err)
	}

	esTexts, err := language.Read("es")
	if err != nil {
		t.Fatal(err)
	}
	bundle := design.Bundle(page.Copy)
	bundle.AddCatalog("es", esTexts.Catalog())

	commits := design.NewCommits()
	started := rx.New(false)
	var capturedCtx context.Context
	rt := &design.Runtime{Kernel: f.Kernel, Commits: commits.Version()}
	mux := router.New()
	mux.Layout(func(ctx context.Context, _ *router.Context, outlet h.Node) h.Node {
		capturedCtx = ctx
		return h.Div(h.If(started.Get, func(ctx context.Context) h.Node { return outlet }), h.Div(h.ID("modal-root")))
	}, func(mux *router.Mux) { mux.Handle("/budgets", page.Page(api)) })

	design.SetLanguage("en")
	ui := app.New(mux,
		app.WithI18n(i18n.Config{DefaultLocale: "en", Supported: []string{"en", "es"}, Bundle: bundle}),
		app.WithSetup(func(ctx context.Context) context.Context { return design.Provide(ctx, rt) }),
	)
	env := testkit.New(t, testkit.WithApp(ui))
	env.SetReducedMotion(true)
	dom := env.HydrateSSR("/budgets")
	started.Set(true)

	waitFor := func(want ...string) string {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			dom.Flush()
			txt := webuitest.PlainText(dom.Text())
			ok := true
			for _, w := range want {
				if !strings.Contains(txt, w) {
					ok = false
					break
				}
			}
			if ok {
				return txt
			}
			time.Sleep(10 * time.Millisecond)
		}
		dom.Flush()
		return webuitest.PlainText(dom.Text())
	}

	enText := waitFor("Your budgets start on", "Open January 2027")
	if strings.Contains(enText, "start on tomorrow") || !strings.Contains(enText, "Your budgets start on Jan 1, 2027") {
		t.Errorf("English Dec 31 -> Jan 1 text = %q, want 'Your budgets start on Jan 1, 2027'", enText)
	}

	// Switch live EN -> ES while the future-start empty state is open.
	design.SetLanguage("es")
	i18n.SetLocale(capturedCtx, "es")
	commits.Version().Update(func(n uint64) uint64 { return n + 1 })
	esText := waitFor("Tus presupuestos empiezan el 1 ene 2027", "Abrir enero de 2027")
	if !strings.Contains(esText, "Tus presupuestos empiezan el 1 ene 2027") {
		t.Errorf("Spanish after live switch = %q, want 'Tus presupuestos empiezan el 1 ene 2027'", esText)
	}
	if !strings.Contains(esText, "Abrir enero de 2027") {
		t.Errorf("Spanish month button after live switch = %q, want 'Abrir enero de 2027'", esText)
	}
}
