// SPDX-License-Identifier: MIT

//go:build js && wasm

package webui

import (
	"context"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/interop"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	documentsapi "github.com/monstercameron/CashFlux/internal/kernel/documents"
	pagesapi "github.com/monstercameron/CashFlux/internal/kernel/pages"
	reportsapi "github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/gate"
	"github.com/monstercameron/CashFlux/internal/webui/language"
	"github.com/monstercameron/CashFlux/internal/webui/pages/accounts"
	"github.com/monstercameron/CashFlux/internal/webui/pages/settings"
	"github.com/monstercameron/CashFlux/internal/webui/saving"
	"github.com/monstercameron/CashFlux/internal/webui/shell"
	"github.com/monstercameron/CashFlux/internal/webui/update"
	"github.com/monstercameron/CashFlux/internal/webui/wrong"
)

type countingDocs struct {
	documentsapi.API
	pages atomic.Int32
}

func (c *countingDocs) Page(ctx context.Context, view documentsapi.View) (documentsapi.Page, error) {
	c.pages.Add(1)
	return c.API.Page(ctx, view)
}

type countingReports struct {
	reportsapi.API
	pages atomic.Int32
}

func (c *countingReports) Page(ctx context.Context, view reportsapi.View) (reportsapi.Page, error) {
	c.pages.Add(1)
	return c.API.Page(ctx, view)
}

func (c *countingReports) Summary(ctx context.Context, view reportsapi.View) (reportsapi.Page, error) {
	c.pages.Add(1)
	return c.API.Summary(ctx, view)
}

type countingPages struct {
	pagesapi.API
	pages atomic.Int32
}

func (c *countingPages) Page(ctx context.Context, slug string) (pagesapi.Page, error) {
	c.pages.Add(1)
	return c.API.Page(ctx, slug)
}

func mountBrowserApp(t *testing.T, ui *app.App, ready <-chan struct{}, start string) func() {
	t.Helper()
	if !interop.IsBrowser() {
		t.Skip("needs a browser")
	}
	doc, ok := interop.JSGlobal("document")
	if !ok {
		t.Fatal("document unavailable")
	}
	body, err := interop.SafeGet(doc, "body")
	if err != nil || body == nil {
		t.Fatalf("document.body unavailable: %v", err)
	}
	if hist, ok := interop.JSGlobal("history"); ok {
		interop.Call(hist, "replaceState", map[string]any{}, "", start)
	}

	root, ok := interop.Call(doc, "createElement", "div")
	if !ok || root == nil {
		t.Fatal("failed to create mount root")
	}
	if err := interop.SafeSet(root, "id", "mount-test-root"); err != nil {
		t.Fatalf("failed to set mount root id: %v", err)
	}
	interop.Call(body, "appendChild", root)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
		}
		interop.Call(root, "remove")
	})

	go func() {
		done <- ui.MountContext(ctx, "#mount-test-root")
	}()
	select {
	case <-ready:
	case err := <-done:
		t.Fatalf("app exited before ready: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for app mount")
	}

	settle := func() {
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			time.Sleep(15 * time.Millisecond)
			if busy, ok := interop.Call(doc, "querySelector", `main [aria-busy="true"]`); ok && busy == nil {
				time.Sleep(25 * time.Millisecond)
				return
			}
		}
	}
	settle()
	return settle
}

// TestEveryPageMountsOnceInBrowser mounts the real app in Chromium and navigates to every page
// returned by pages(...). It fails if any page mounts more than once, is speculatively cleaned up
// during its own navigation, or if /documents, /reports, or /p/{slug} calls its area's Page query
// more than once (catching the GoWebFrameWerks v1.23.1 h.Key -> h.For double-render fault on
// h.Fragment and nested control flow).
func TestEveryPageMountsOnceInBrowser(t *testing.T) {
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
	docs := &countingDocs{API: host.Documents}
	host.Documents = docs
	reps := &countingReports{API: host.Reports}
	host.Reports = reps
	ownPages := &countingPages{API: host.Pages}
	host.Pages = ownPages

	own, err := host.Pages.List(context.Background())
	if err != nil || len(own.Pages) == 0 {
		t.Fatalf("sample household has no custom page: %v", err)
	}
	slug := own.Pages[0].Slug

	var (
		mounts   = map[string]int{}
		cleanups = map[string]int{}
		liveRC   *router.Context
	)
	all := pages(host, accounts.Device{}, settings.Device{}, true, false)
	copies := []i18n.Catalog{shell.Copy, saving.Copy, gate.Copy, update.Copy, wrong.Copy}
	var routes []string
	for i := range all {
		if all[i].page == nil {
			all[i].page = shell.Soon(kit.Msg("web.nav." + all[i].id))
		}
		copies = append(copies, all[i].copy)
		orig := all[i].page
		all[i].page = func(ctx context.Context, rc *router.Context) h.Node {
			liveRC = rc
			p := rc.Path(rx.Untracked())
			mounts[p]++
			rx.OnCleanup(ctx, func() { cleanups[p]++ })
			return orig(ctx, rc)
		}
		routes = append(routes, strings.Replace(all[i].path, "{slug}", slug, 1))
	}
	routes = append(routes, "/debt?view=credit", "/debt?view=loans")

	mux := router.New(router.WithA11yFocus())
	areas := shell.Areas{Household: host.Household, Pages: host.Pages, Settings: host.Settings, Menu: host.Menu, Notifications: host.Notifications, Search: host.Search}
	baseFrame := shell.Frame(areas)
	frame := func(ctx context.Context, rc *router.Context, outlet h.Node) h.Node {
		liveRC = rc
		return baseFrame(ctx, rc, outlet)
	}
	mountPages(mux, frame, all)
	mux.NotFound(shell.Missing(areas))

	bundle := design.Bundle(copies...)
	initLanguages(bundle)
	ready := make(chan struct{}, 1)
	ui := app.New(mux,
		app.WithOnMount(func(context.Context) {
			select {
			case ready <- struct{}{}:
			default:
			}
		}),
		app.WithGlobalCSS(design.GlobalCSS(design.Theme())...),
		app.WithI18n(i18n.Config{DefaultLocale: "en", Supported: append([]string{language.English}, language.Tags()...), Bundle: bundle}),
		app.WithSetup(func(ctx context.Context) context.Context {
			return design.Provide(shell.WithMotion(ctx), &design.Runtime{
				Kernel:  host.Kernel,
				Commits: commits.Version(),
				Problem: func(err error) string { return err.Error() },
				Notices: func([]kernel.Notice) string { return "" },
			})
		}),
	)

	settle := mountBrowserApp(t, ui, ready, "/about")
	if liveRC == nil {
		t.Fatal("router context was not captured")
	}

	for _, route := range routes {
		neutral := "/about"
		if route == "/about" {
			neutral = "/help"
		}
		liveRC.Navigate(neutral)
		settle()

		clear(mounts)
		clear(cleanups)
		docs.pages.Store(0)
		reps.pages.Store(0)
		ownPages.pages.Store(0)

		liveRC.Navigate(route)
		settle()

		targetPath := route
		if idx := strings.IndexByte(route, '?'); idx >= 0 {
			targetPath = route[:idx]
		}
		if got := mounts[targetPath]; got != 1 {
			t.Errorf("%s: mounted %d times (want 1); all mounts=%v cleanups=%v", route, got, mounts, cleanups)
		}
		if got := cleanups[targetPath]; got != 0 {
			t.Errorf("%s: cleaned up %d times during its own navigation (want 0); all mounts=%v cleanups=%v", route, got, mounts, cleanups)
		}
		switch {
		case targetPath == "/documents":
			if got := docs.pages.Load(); got != 1 {
				t.Errorf("/documents: documents.API.Page called %d times (want 1)", got)
			}
		case targetPath == "/reports":
			if got := reps.pages.Load(); got != 1 {
				t.Errorf("/reports: reports.API.Page called %d times (want 1)", got)
			}
		case strings.HasPrefix(targetPath, "/p/"):
			if got := ownPages.pages.Load(); got != 1 {
				t.Errorf("%s: pages.API.Page called %d times (want 1)", route, got)
			}
		}
	}
}
