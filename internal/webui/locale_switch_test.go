// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"context"
	"fmt"
	"io"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/device"
	words "github.com/monstercameron/CashFlux/internal/i18n"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernelcopy"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/gate"
	"github.com/monstercameron/CashFlux/internal/webui/language"
	"github.com/monstercameron/CashFlux/internal/webui/pages/accounts"
	"github.com/monstercameron/CashFlux/internal/webui/pages/settings"
	"github.com/monstercameron/CashFlux/internal/webui/saving"
	"github.com/monstercameron/CashFlux/internal/webui/shell"
	"github.com/monstercameron/CashFlux/internal/webui/update"
)

type pageSnapshot struct {
	text         string
	ariaLabels   []string
	titles       []string
	placeholders []string
}

func snapshotPage(dom *testkit.TestDOM) pageSnapshot {
	var snap pageSnapshot
	snap.text = normalizeSpace(dom.Text())
	for _, el := range dom.QueryAll("[aria-label]") {
		if v, ok := el.Attr("aria-label"); ok && strings.TrimSpace(v) != "" {
			snap.ariaLabels = append(snap.ariaLabels, normalizeSpace(v))
		}
	}
	for _, el := range dom.QueryAll("[title]") {
		if v, ok := el.Attr("title"); ok && strings.TrimSpace(v) != "" {
			snap.titles = append(snap.titles, normalizeSpace(v))
		}
	}
	for _, el := range dom.QueryAll("[placeholder]") {
		if v, ok := el.Attr("placeholder"); ok && strings.TrimSpace(v) != "" {
			snap.placeholders = append(snap.placeholders, normalizeSpace(v))
		}
	}
	return snap
}

func normalizeSpace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func diffSnapshots(want, got pageSnapshot) string {
	var diffs []string
	if want.text != got.text {
		diffs = append(diffs, fmt.Sprintf("text differs:\n  want: %q\n  got:  %q", want.text, got.text))
	}
	if !slices.Equal(want.ariaLabels, got.ariaLabels) {
		diffs = append(diffs, fmt.Sprintf("aria-label differs:\n  want: %q\n  got:  %q", want.ariaLabels, got.ariaLabels))
	}
	if !slices.Equal(want.titles, got.titles) {
		diffs = append(diffs, fmt.Sprintf("title differs:\n  want: %q\n  got:  %q", want.titles, got.titles))
	}
	if !slices.Equal(want.placeholders, got.placeholders) {
		diffs = append(diffs, fmt.Sprintf("placeholder differs:\n  want: %q\n  got:  %q", want.placeholders, got.placeholders))
	}
	return strings.Join(diffs, "\n")
}

// TestLiveLanguageSwitchMatchesFreshRender pins R7-5-1: switching an open page from English to
// Spanish (and from Spanish to English) without remounting the page updates every visible text,
// aria-label, tooltip title, and placeholder to match opening that page directly in the target
// language.
func TestLiveLanguageSwitchMatchesFreshRender(t *testing.T) {
	runtime.GOMAXPROCS(1)
	prevLang := design.Language()
	t.Cleanup(func() { design.SetLanguage(prevLang) })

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
		t.Fatalf("sample household has no custom page: %v", err)
	}
	allPages := pages(host, accounts.Device{}, settings.Device{}, false, false)
	catalogs := []i18n.Catalog{shell.Copy, saving.Copy, gate.Copy, update.Copy}
	for _, p := range allPages {
		catalogs = append(catalogs, p.copy)
	}
	bundle := design.Bundle(catalogs...)
	initLanguages(bundle)
	enWords := words.DefaultBundle()
	translate := translated(func(key string, args ...any) string { return enWords.T(words.English, key, args...) })

	openAt := func(t *testing.T, p page, address, locale string) (*testkit.TestDOM, context.Context, *design.Runtime) {
		t.Helper()
		design.SetLanguage(locale)
		started := rx.New(false)
		var capturedCtx context.Context
		rt := &design.Runtime{
			Kernel:  host.Kernel,
			Commits: commits.Version(),
			Problem: func(err error) string { return kernelcopy.Problem(err, translate, saidDays) },
			Notices: func(notices []kernel.Notice) string { return kernelcopy.Notices(notices, translate, saidDays) },
		}
		mux := router.New()
		mux.Layout(func(ctx context.Context, _ *router.Context, outlet h.Node) h.Node {
			capturedCtx = ctx
			return h.Div(h.If(started.Get, func(ctx context.Context) h.Node {
				return h.Div(outlet, design.Messages(ctx))
			}), h.Div(h.ID("modal-root")))
		}, func(mux *router.Mux) { mux.Handle(p.path, p.page) })
		ui := app.New(mux,
			app.WithI18n(i18n.Config{DefaultLocale: locale, Supported: append([]string{language.English}, language.Tags()...), Bundle: bundle}),
			app.WithSetup(func(ctx context.Context) context.Context {
				return design.Provide(shell.WithMotion(ctx), rt)
			}),
		)
		env := testkit.New(t, testkit.WithApp(ui))
		env.SetReducedMotion(true)
		dom := env.HydrateSSR(address)
		i18n.SetLocale(capturedCtx, locale)
		started.Set(true)
		dom.Flush()
		settle(t, dom, rt)
		return dom, capturedCtx, rt
	}

	for _, p := range allPages {
		if p.page == nil {
			continue
		}
		address := p.path
		if strings.Contains(address, "{slug}") {
			address = strings.Replace(address, "{slug}", own.Pages[0].Slug, 1)
		}
		t.Run(p.id, func(t *testing.T) {
			// Fresh ES and fresh EN references.
			domES, _, _ := openAt(t, p, address, "es")
			wantES := snapshotPage(domES)
			domEN, _, _ := openAt(t, p, address, "en")
			wantEN := snapshotPage(domEN)

			// Switch live EN -> ES on the open EN page.
			domSwitchES, ctxES, rtES := openAt(t, p, address, "en")
			design.SetLanguage("es")
			i18n.SetLocale(ctxES, "es")
			commits.Version().Update(func(n uint64) uint64 { return n + 1 })
			settle(t, domSwitchES, rtES)
			if diff := diffSnapshots(wantES, snapshotPage(domSwitchES)); diff != "" {
				t.Errorf("EN -> ES mismatch on %s:\n%s", address, diff)
			}

			// Switch live ES -> EN on the open ES page.
			domSwitchEN, ctxEN, rtEN := openAt(t, p, address, "es")
			design.SetLanguage("en")
			i18n.SetLocale(ctxEN, "en")
			commits.Version().Update(func(n uint64) uint64 { return n + 1 })
			settle(t, domSwitchEN, rtEN)
			if diff := diffSnapshots(wantEN, snapshotPage(domSwitchEN)); diff != "" {
				t.Errorf("ES -> EN mismatch on %s:\n%s", address, diff)
			}
		})
	}

	t.Run("preserves_open_form", func(t *testing.T) {
		var txPage page
		for _, p := range allPages {
			if p.id == "transactions" {
				txPage = p
				break
			}
		}
		dom, ctx, rt := openAt(t, txPage, "/transactions?open=new", "en")
		// Wait for form inputs to mount.
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			dom.Flush()
			if len(dom.QueryAll(`[role="dialog"] input`)) > 0 {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		inputs := dom.QueryAll(`[role="dialog"] input`)
		if len(inputs) == 0 {
			t.Fatalf("expected input in new transaction form, got: %s", dom.Text())
		}
		typed := inputs[0]
		typed.Input("125.50")
		dom.Flush()
		if got := typed.Value(); got != "125.50" {
			t.Fatalf("expected typed value before switch, got %q", got)
		}
		if !strings.Contains(dom.Text(), "Where") {
			t.Fatalf("expected English whoLabel before switch, got: %s", dom.Text())
		}

		// Switch EN -> ES without remounting the page or form.
		design.SetLanguage("es")
		i18n.SetLocale(ctx, "es")
		commits.Version().Update(func(n uint64) uint64 { return n + 1 })
		settle(t, dom, rt)

		if got := typed.Value(); got != "125.50" {
			t.Errorf("typed value lost after live language switch: got %q", got)
		}
		if !strings.Contains(dom.Text(), "Dónde") {
			t.Errorf("expected Spanish whoLabel after live language switch, got: %s", dom.Text())
		}
	})
}

func settle(t *testing.T, dom *testkit.TestDOM, rt *design.Runtime) {
	t.Helper()
	// Wait on definite completion signs: zero in-flight Read/ReadBy queries (including refetches
	// triggered by commits and deferred stage reads), zero aria-busy elements, zero pending row
	// spacers, and no DOM change across a full reactive flush.
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		dom.Flush()
		if rt.ReadsPending() || len(dom.QueryAll(`[aria-busy="true"]`)) > 0 || len(dom.QueryAll(`[data-row-room]`)) > 0 {
			runtime.Gosched()
			time.Sleep(time.Millisecond)
			continue
		}
		before := dom.Text()
		dom.Flush()
		if !rt.ReadsPending() && len(dom.QueryAll(`[aria-busy="true"]`)) == 0 && len(dom.QueryAll(`[data-row-room]`)) == 0 && dom.Text() == before {
			return
		}
		runtime.Gosched()
	}
	dom.Flush()
	t.Fatalf("page did not settle within timeout (readsPending=%v busy=%d rowRooms=%d)",
		rt.ReadsPending(), len(dom.QueryAll(`[aria-busy="true"]`)), len(dom.QueryAll(`[data-row-room]`)))
}
