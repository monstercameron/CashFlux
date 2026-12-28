// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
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
	"github.com/monstercameron/CashFlux/internal/domain"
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
	entered := state.Transactions()
	like := entered[slices.IndexFunc(entered, func(one domain.Transaction) bool { return one.TransferAccountID == "" && one.Payee != "" })]
	for _, id := range []string{"twice-1", "twice-2"} { // two that say the same, with nothing in them that is another word in Spanish
		one := domain.Transaction{ID: id, AccountID: like.AccountID, Date: like.Date, Payee: "Corner Bakery", Desc: "Corner Bakery", Amount: like.Amount, Source: domain.TxnSourceManual}
		if err := state.PutTransaction(one); err != nil {
			t.Fatal(err)
		}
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
	translate := Translated(func(key string, args ...any) string { return enWords.T(words.English, key, args...) })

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
				ctx = design.Provide(shell.WithMotion(ctx), rt)
				rests.Store(rt, newRest(ctx))
				return ctx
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

	// The language changes in two steps, first for days and then for all other words. A part of a page can be
	// drawn between them, and must not keep the words of then.
	change := func(t *testing.T, dom *testkit.TestDOM, ctx context.Context, rt *design.Runtime, tag string) {
		t.Helper()
		design.SetLanguage(tag)
		commits.Version().Update(func(n uint64) uint64 { return n + 1 })
		settle(t, dom, rt)
		i18n.SetLocale(ctx, tag)
		commits.Version().Update(func(n uint64) uint64 { return n + 1 })
		settle(t, dom, rt)
	}

	for _, p := range allPages {
		if p.page == nil {
			continue
		}
		address := p.path
		if strings.Contains(address, "{slug}") {
			address = strings.Replace(address, "{slug}", own.Pages[0].Slug, 1)
		}
		if p.id == "duplicates" {
			address += "?open=twice-1"
		}
		t.Run(p.id, func(t *testing.T) {
			// Fresh ES and fresh EN references.
			domES, _, _ := openAt(t, p, address, "es")
			wantES := snapshotPage(domES)
			domEN, _, _ := openAt(t, p, address, "en")
			wantEN := snapshotPage(domEN)

			// Switch live EN -> ES on the open EN page.
			domSwitchES, ctxES, rtES := openAt(t, p, address, "en")
			change(t, domSwitchES, ctxES, rtES, "es")
			if diff := diffSnapshots(wantES, snapshotPage(domSwitchES)); diff != "" {
				t.Errorf("EN -> ES mismatch on %s:\n%s", address, diff)
			}

			// Switch live ES -> EN on the open ES page.
			domSwitchEN, ctxEN, rtEN := openAt(t, p, address, "es")
			change(t, domSwitchEN, ctxEN, rtEN, "en")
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

// rests are those of the windows of these tests, by their *design.Runtime.
var rests sync.Map

func settle(t *testing.T, dom *testkit.TestDOM, rt *design.Runtime) {
	t.Helper()
	found, _ := rests.Load(rt)
	found.(*rest).wait(t, dom)
}

// TestNoStaticResolvedKitLit refuses kit.Lit(... .Resolve(...)) across internal/webui so live
// language switches cannot get stuck on strings baked at mount time (R7-5B-6).
func TestNoStaticResolvedKitLit(t *testing.T) {
	fset := token.NewFileSet()
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Lit" {
				return true
			}
			id, ok := sel.X.(*ast.Ident)
			if !ok || id.Name != "kit" {
				return true
			}
			for _, arg := range call.Args {
				hasResolve := false
				ast.Inspect(arg, func(inner ast.Node) bool {
					c, ok := inner.(*ast.CallExpr)
					if !ok {
						return true
					}
					if s, ok := c.Fun.(*ast.SelectorExpr); ok && s.Sel.Name == "Resolve" {
						hasResolve = true
						return false
					}
					return true
				})
				if hasResolve {
					pos := fset.Position(call.Pos())
					t.Errorf("%s:%d: kit.Lit wraps .Resolve(...); pass the reactive kit.Text or kit.Msg/kit.Fn directly", pos.Filename, pos.Line)
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestLiveLanguageSwitchShellAndOpenDrawers pins R7-5B-6: live EN -> ES language switches update
// shell chrome (hidden-page notice, bell label, person button & drawer, arrange-menu drawer & group
// form) as well as shared design drawers (TimeShown, Arranger, and KindOptions pickers).
func TestLiveLanguageSwitchShellAndOpenDrawers(t *testing.T) {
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
	if _, err := host.Settings.SetPageHidden(t.Context(), "budgets", true); err != nil {
		t.Fatal(err)
	}
	allPages := pages(host, accounts.Device{}, settings.Device{}, false, false)
	catalogs := []i18n.Catalog{shell.Copy, saving.Copy, gate.Copy, update.Copy}
	for _, p := range allPages {
		catalogs = append(catalogs, p.copy)
	}
	bundle := design.Bundle(catalogs...)
	initLanguages(bundle)
	enWords := words.DefaultBundle()
	translate := Translated(func(key string, args ...any) string { return enWords.T(words.English, key, args...) })

	openShell := func(t *testing.T, address, locale string) (*testkit.TestDOM, context.Context, *design.Runtime) {
		t.Helper()
		if _, err := host.Settings.SetLanguage(t.Context(), locale); err != nil {
			t.Fatal(err)
		}
		design.SetLanguage(locale)
		started := rx.New(false)
		var capturedCtx context.Context
		rt := &design.Runtime{
			Kernel:  host.Kernel,
			Commits: commits.Version(),
			Problem: func(err error) string { return kernelcopy.Problem(err, translate, saidDays) },
			Notices: func(notices []kernel.Notice) string { return kernelcopy.Notices(notices, translate, saidDays) },
		}
		frame := shell.Frame(shell.Areas{
			Household: host.Household, Pages: host.Pages, Settings: host.Settings,
			Menu: host.Menu, Notifications: host.Notifications, Search: host.Search,
		})
		mux := router.New()
		mux.Layout(func(ctx context.Context, rc *router.Context, outlet h.Node) h.Node {
			capturedCtx = ctx
			return h.Div(h.If(started.Get, func(ctx context.Context) h.Node {
				return frame(ctx, rc, outlet)
			}), h.Div(h.ID("modal-root")))
		}, func(mux *router.Mux) {
			for _, p := range allPages {
				if p.page != nil {
					mux.Handle(p.path, p.page)
				}
			}
		})
		ui := app.New(mux,
			app.WithI18n(i18n.Config{DefaultLocale: locale, Supported: append([]string{language.English}, language.Tags()...), Bundle: bundle}),
			app.WithSetup(func(ctx context.Context) context.Context {
				ctx = design.Provide(shell.WithMotion(ctx), rt)
				rests.Store(rt, newRest(ctx))
				return ctx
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

	switchToES := func(t *testing.T, dom *testkit.TestDOM, ctx context.Context, rt *design.Runtime) {
		t.Helper()
		if _, err := host.Settings.SetLanguage(t.Context(), "es"); err != nil {
			t.Fatal(err)
		}
		design.SetLanguage("es")
		i18n.SetLocale(ctx, "es")
		commits.Version().Update(func(n uint64) uint64 { return n + 1 })
		settle(t, dom, rt)
	}

	t.Run("shell_hidden_bell_person_and_menu_drawer", func(t *testing.T) {
		dom, ctx, rt := openShell(t, "/budgets", "en")
		// Hidden-page notice, bell button, and person button start in English.
		if !strings.Contains(dom.Text(), "Budgets is hidden from the menu") {
			t.Fatalf("expected English hidden-page notice, got: %s", dom.Text())
		}
		// Open person drawer so its title is mounted before the language switch.
		if persons := dom.QueryAll("#person"); len(persons) > 0 {
			persons[0].Click()
			settle(t, dom, rt)
		}
		switchToES(t, dom, ctx, rt)

		if strings.Contains(dom.Text(), "Budgets is hidden") || !strings.Contains(dom.Text(), "Presupuestos") {
			t.Errorf("hidden-page notice stayed in English after live switch: %s", dom.Text())
		}
		for _, el := range dom.QueryAll("aside[aria-label]") {
			if lbl, _ := el.Attr("aria-label"); lbl == "Hidden page" {
				t.Errorf("hidden-page aside aria-label stayed %q after live switch", lbl)
			}
		}
		for _, el := range dom.QueryAll("#notifications") {
			if lbl, _ := el.Attr("aria-label"); strings.Contains(lbl, "Notifications") || strings.Contains(lbl, "new") {
				t.Errorf("bell aria-label stayed English after live switch: %q", lbl)
			}
		}
		for _, el := range dom.QueryAll("#person") {
			if lbl, _ := el.Attr("aria-label"); strings.Contains(lbl, "Signed in as") || strings.Contains(lbl, "Who is using") || strings.Contains(lbl, "Lock") {
				t.Errorf("person button aria-label stayed English after live switch: %q", lbl)
			}
		}
		for _, el := range dom.QueryAll(`#people h2`) {
			if txt := normalizeSpace(el.Text()); strings.Contains(txt, "Who is using") || txt == "Lock" {
				t.Errorf("open person drawer title stayed English after live switch: %q", txt)
			}
		}
	})

	t.Run("arrange_menu_drawer_and_group_form", func(t *testing.T) {
		dom, ctx, rt := openShell(t, "/", "en")
		// Open navigation drawer ("All pages") first, then click "Arrange menu".
		for _, b := range dom.QueryAll("button") {
			if strings.Contains(normalizeSpace(b.Text()), "All pages") {
				b.Click()
				settle(t, dom, rt)
				break
			}
		}
		clicked := false
		for _, b := range dom.QueryAll("button") {
			if strings.Contains(normalizeSpace(b.Text()), "Customize") {
				b.Click()
				clicked = true
				break
			}
		}
		if !clicked {
			t.Fatalf("Customize menu button not found")
		}
		settle(t, dom, rt)
		switchToES(t, dom, ctx, rt)
		for _, h2 := range dom.QueryAll(`#menu-drawer h2`) {
			if txt := normalizeSpace(h2.Text()); txt == "Arrange menu" || txt == "Your menu" {
				t.Errorf("open Arrange menu drawer title stayed English: %q", txt)
			}
		}
		if strings.Contains(dom.Text(), "entries") || strings.Contains(dom.Text(), "This is only your menu") {
			t.Errorf("Arrange menu parts stayed English after live switch: %s", dom.Text())
		}
		// Switch back to EN, open "New group" form, then switch live to ES to verify menuform options.
		if _, err := host.Settings.SetLanguage(t.Context(), "en"); err != nil {
			t.Fatal(err)
		}
		design.SetLanguage("en")
		i18n.SetLocale(ctx, "en")
		commits.Version().Update(func(n uint64) uint64 { return n + 1 })
		settle(t, dom, rt)
		openedForm := false
		for _, b := range dom.QueryAll(`[role="dialog"] button`) {
			if strings.Contains(normalizeSpace(b.Text()), "New group") {
				b.Click()
				openedForm = true
				settle(t, dom, rt)
				break
			}
		}
		if !openedForm {
			t.Fatalf("New group button not found inside menu drawer")
		}
		switchToES(t, dom, ctx, rt)
		for _, h2 := range dom.QueryAll(`[role="dialog"] h2`) {
			if txt := normalizeSpace(h2.Text()); txt == "New group" {
				t.Errorf("open New group drawer title stayed English: %q", txt)
			}
		}
		for _, opt := range dom.QueryAll(`[role="dialog"] [role="option"]`) {
			if txt := normalizeSpace(opt.Text()); txt == "Transactions" || txt == "Budgets" {
				t.Errorf("menuform page option stayed English after live switch: %q", txt)
			}
		}
	})

	t.Run("open_design_drawers_time_arranger_and_kind_options", func(t *testing.T) {
		// 1. TimeShown drawer (?open=time on /reports)
		domTime, ctxTime, rtTime := openShell(t, "/reports?open=time", "en")
		switchToES(t, domTime, ctxTime, rtTime)
		for _, opt := range domTime.QueryAll(`[role="dialog"] option`) {
			if txt := normalizeSpace(opt.Text()); strings.Contains(txt, "December") || strings.Contains(txt, "January") {
				t.Errorf("TimeShown month option stayed English after live switch: %q", txt)
			}
		}
		if strings.Contains(domTime.Text(), "Last 12 months") {
			t.Errorf("TimeShown 12-month radio stayed English after live switch")
		}

		// 2. Arranger drawer (/?open=arrange on Home)
		domArr, ctxArr, rtArr := openShell(t, "/?open=arrange", "en")
		switchToES(t, domArr, ctxArr, rtArr)
		for _, el := range domArr.QueryAll(`[role="dialog"] button[aria-label]`) {
			if lbl, _ := el.Attr("aria-label"); strings.HasPrefix(lbl, "Move ") || strings.HasPrefix(lbl, "Add ") {
				t.Errorf("Arranger button aria-label stayed English after live switch: %q", lbl)
			}
		}
		if strings.Contains(domArr.Text(), "On the page") || strings.Contains(domArr.Text(), "Not on the page") {
			t.Errorf("Arranger group titles stayed English after live switch")
		}

		// 3. KindOptions picker (/accounts?open=new)
		domAcc, ctxAcc, rtAcc := openShell(t, "/accounts?open=new", "en")
		switchToES(t, domAcc, ctxAcc, rtAcc)
		for _, opt := range domAcc.QueryAll(`[role="dialog"] option`) {
			if txt := normalizeSpace(opt.Text()); txt == "Checking" || txt == "Savings" || txt == "Credit card" {
				t.Errorf("KindOptions option stayed English after live switch: %q", txt)
			}
		}
	})
}
