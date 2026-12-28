// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/gate"
	"github.com/monstercameron/CashFlux/internal/webui/saving"
	"github.com/monstercameron/CashFlux/internal/webui/shell"
)

func mountTestApp(t *testing.T, frame router.LayoutFunc, all []page, start string) (*testkit.Env, *testkit.TestDOM, *router.Context) {
	t.Helper()
	mux := router.New(router.WithA11yFocus())
	mountPages(mux, frame, all)
	ui := app.New(mux,
		app.WithI18n(i18n.Config{DefaultLocale: "en", Supported: []string{"en"}, Bundle: design.Bundle(shell.Copy, gate.Copy, saving.Copy)}),
		app.WithSetup(func(ctx context.Context) context.Context {
			return design.Provide(ctx, &design.Runtime{Commits: rx.New(uint64(0))})
		}),
	)
	env := testkit.New(t, testkit.WithApp(ui), testkit.InitialURL(start))
	dom := env.MountApp()
	return env, dom, dom.Router()
}

func TestKeptFrameMountsOnceAndSwapsOnlyPage(t *testing.T) {
	frameBuilds, oneBuilds, twoBuilds, oneDisposed := 0, 0, 0, 0
	var oneSawPaths []string

	frame := func(_ context.Context, _ *router.Context, outlet h.Node) h.Node {
		frameBuilds++
		return h.Div(h.Data("shell", "1"), h.Main(outlet))
	}
	one := func(ctx context.Context, rc *router.Context) h.Node {
		oneBuilds++
		rx.OnCleanup(ctx, func() { oneDisposed++ })
		rx.WatchSync(ctx, func(t *rx.Track) {
			oneSawPaths = append(oneSawPaths, rc.Location(t).Path)
		})
		return h.H1(h.T("Page One"))
	}
	two := func(ctx context.Context, _ *router.Context) h.Node {
		twoBuilds++
		return h.H1(h.T("Page Two"))
	}

	env, dom, rc := mountTestApp(t, frame, []page{
		{id: "one", path: "/one", page: one},
		{id: "two", path: "/two", page: two},
	}, "/one")

	if frameBuilds != 1 || oneBuilds != 1 || twoBuilds != 0 {
		t.Fatalf("initial: frame=%d one=%d two=%d", frameBuilds, oneBuilds, twoBuilds)
	}

	rc.Navigate("/two")
	env.Flush()
	if frameBuilds != 1 {
		t.Fatalf("frame rebuilt on navigation: %d", frameBuilds)
	}
	if twoBuilds != 1 || oneDisposed != 1 {
		t.Fatalf("swap: twoBuilds=%d oneDisposed=%d", twoBuilds, oneDisposed)
	}
	if !strings.Contains(dom.Text(), "Page Two") || strings.Contains(dom.Text(), "Page One") {
		t.Fatalf("unexpected DOM after /two: %q", dom.Text())
	}
	for _, seen := range oneSawPaths {
		if seen != "/one" {
			t.Errorf("old page watcher ran with new path %q (saw %v)", seen, oneSawPaths)
		}
	}

	// Unknown address renders shell.Lost inside the same frame without rebuilding it.
	rc.Navigate("/nowhere")
	env.Flush()
	if frameBuilds != 1 {
		t.Fatalf("frame rebuilt for unknown path: %d", frameBuilds)
	}
	if !strings.Contains(dom.Text(), "There is no page here") {
		t.Fatalf("unknown path did not show Lost: %q", dom.Text())
	}
}

func TestQueryDoesNotBleedAcrossPages(t *testing.T) {
	frameBuilds, twoBuilds := 0, 0
	var twoInitialOpen, twoInitialFilter string
	var oneSawQueries []string

	frame := func(_ context.Context, _ *router.Context, outlet h.Node) h.Node {
		frameBuilds++
		return h.Main(outlet)
	}
	one := func(ctx context.Context, rc *router.Context) h.Node {
		rx.WatchSync(ctx, func(t *rx.Track) {
			oneSawQueries = append(oneSawQueries, rc.Path(t)+"?"+rc.Query(t, "open")+"&"+rc.Query(t, "filter"))
		})
		return h.H1(h.T("One"))
	}
	two := func(ctx context.Context, rc *router.Context) h.Node {
		twoBuilds++
		first := true
		rx.WatchSync(ctx, func(t *rx.Track) {
			open, filter := rc.Query(t, "open"), rc.Query(t, "filter")
			if first {
				first = false
				twoInitialOpen, twoInitialFilter = open, filter
			}
		})
		return h.H1(h.Text(func(t *rx.Track) string { return "Two:" + rc.Query(t, "open") }))
	}

	env, dom, rc := mountTestApp(t, frame, []page{
		{id: "one", path: "/one", page: one},
		{id: "two", path: "/two", page: two},
	}, "/one?open=tx-1&filter=food")

	rc.Navigate("/two")
	env.Flush()
	if frameBuilds != 1 || twoBuilds != 1 {
		t.Fatalf("counts: frame=%d two=%d", frameBuilds, twoBuilds)
	}
	if twoInitialOpen != "" || twoInitialFilter != "" {
		t.Fatalf("query bled into /two: open=%q filter=%q", twoInitialOpen, twoInitialFilter)
	}
	for _, q := range oneSawQueries {
		if !strings.HasPrefix(q, "/one?") {
			t.Errorf("old page ran with new address: %q", q)
		}
	}

	// Query-only navigation on /two updates in place without remounting /two.
	rc.SetQuery("open", "acc-2")
	env.Flush()
	if twoBuilds != 1 || !strings.Contains(dom.Text(), "Two:acc-2") {
		t.Fatalf("query-only change remounted or missed update: twoBuilds=%d text=%q", twoBuilds, dom.Text())
	}
}

func TestOldPageLeaveGuardIsRemovedOnNavigation(t *testing.T) {
	dirty := rx.New(true)
	frame := func(_ context.Context, _ *router.Context, outlet h.Node) h.Node { return h.Main(outlet) }
	one := func(ctx context.Context, _ *router.Context) h.Node {
		router.OnBeforeLeave(ctx, func(router.Location) bool { return !dirty.Peek() })
		return h.H1(h.T("One"))
	}
	two := func(_ context.Context, _ *router.Context) h.Node { return h.H1(h.T("Two")) }
	three := func(_ context.Context, _ *router.Context) h.Node { return h.H1(h.T("Three")) }

	env, dom, rc := mountTestApp(t, frame, []page{
		{id: "one", path: "/one", page: one},
		{id: "two", path: "/two", page: two},
		{id: "three", path: "/three", page: three},
	}, "/one")

	// Blocked while dirty.
	rc.Navigate("/two")
	env.Flush()
	if rc.Path(rx.Untracked()) != "/one" || !strings.Contains(dom.Text(), "One") {
		t.Fatalf("dirty leave guard did not block navigation: path=%q", rc.Path(rx.Untracked()))
	}

	// Allowed once clean; leaving /one removes its guard even if dirty flips back to true.
	dirty.Set(false)
	rc.Navigate("/two")
	env.Flush()
	if rc.Path(rx.Untracked()) != "/two" {
		t.Fatalf("expected /two, got %q", rc.Path(rx.Untracked()))
	}
	dirty.Set(true)
	rc.Navigate("/three")
	env.Flush()
	if rc.Path(rx.Untracked()) != "/three" || !strings.Contains(dom.Text(), "Three") {
		t.Fatalf("old page leave guard leaked after unmount: path=%q", rc.Path(rx.Untracked()))
	}
}

func TestCustomRoutePathValueAndCleanup(t *testing.T) {
	frameBuilds, frameDisposed := 0, 0
	frame := func(ctx context.Context, _ *router.Context, outlet h.Node) h.Node {
		frameBuilds++
		rx.OnCleanup(ctx, func() { frameDisposed++ })
		return h.Main(outlet)
	}
	one := func(_ context.Context, _ *router.Context) h.Node { return h.H1(h.T("One")) }
	customPage := func(_ context.Context, rc *router.Context) h.Node {
		return h.H1(h.Text(func(t *rx.Track) string { return "Slug:" + rc.PathValue(t, "slug") }))
	}

	env, dom, rc := mountTestApp(t, frame, []page{
		{id: "one", path: "/one", page: one},
		{id: "custom", path: "/p/{slug}", page: customPage},
	}, "/one")

	rc.Navigate("/p/alpha")
	env.Flush()
	if !strings.Contains(dom.Text(), "Slug:alpha") {
		t.Fatalf("expected Slug:alpha, got %q", dom.Text())
	}
	if frameDisposed != 1 {
		t.Fatalf("leaving /{rest...} did not dispose previous frame owner: disposed=%d", frameDisposed)
	}
	buildsAtAlpha := frameBuilds

	// Parameter change within /p/{slug} keeps its frame mounted.
	rc.Navigate("/p/beta")
	env.Flush()
	if frameBuilds != buildsAtAlpha || !strings.Contains(dom.Text(), "Slug:beta") {
		t.Fatalf("expected kept frame for /p/beta: builds=%d (was %d) text=%q", frameBuilds, buildsAtAlpha, dom.Text())
	}

	// Returning to /{rest...} disposes /p/{slug} and mounts /{rest...} cleanly.
	rc.Navigate("/one")
	env.Flush()
	if frameDisposed != 2 || !strings.Contains(dom.Text(), "One") {
		t.Fatalf("returning from /p/{slug}: disposed=%d text=%q", frameDisposed, dom.Text())
	}
}

// Once anything of a page is gone it is shorter, and the browser may already have moved up.
func TestTheHeightIsHeldBeforeAPageIsPutAway(t *testing.T) {
	var order []string
	leaving := func(name string) router.PageFunc {
		return func(ctx context.Context, rc *router.Context) h.Node {
			disposeOnLeave(ctx)
			keepPlace(ctx, rc, func() { order = append(order, "hold "+name) })
			remove := h.OnUnmount(func(*h.ElRef) { order = append(order, "remove "+name) })
			early := h.If(func(t *rx.Track) bool { return !rc.IsNavigating(t) }, func(context.Context) h.Node { return h.P(remove, h.T("a chart")) })
			return h.Main(remove, h.T(name), early)
		}
	}
	mux := router.New()
	mux.Handle("/one", leaving("one"), router.KeepAlive())
	mux.Handle("/p/{slug}", leaving("own"), router.KeepAlive())
	env := testkit.New(t, testkit.WithApp(app.New(mux)), testkit.InitialURL("/one"))
	rc := env.MountApp().Router()
	for _, step := range []struct{ to, from string }{{"/p/alpha", "one"}, {"/one", "own"}} {
		order = nil
		rc.Navigate(step.to)
		env.Flush()
		hold, remove := slices.Index(order, "hold "+step.from), slices.Index(order, "remove "+step.from)
		if hold < 0 || remove < hold {
			t.Errorf("to %s: %q", step.to, order)
		}
	}
}

func TestMovedRedirectDisposesPreviousFrame(t *testing.T) {
	frameDisposed := 0
	frame := func(ctx context.Context, _ *router.Context, outlet h.Node) h.Node {
		rx.OnCleanup(ctx, func() { frameDisposed++ })
		return h.Main(outlet)
	}
	recurring := func(_ context.Context, _ *router.Context) h.Node { return h.H1(h.T("Recurring")) }
	one := func(_ context.Context, _ *router.Context) h.Node { return h.H1(h.T("One")) }

	env, dom, rc := mountTestApp(t, frame, []page{
		{id: "one", path: "/one", page: one},
		{id: "recurring", path: "/recurring", page: recurring},
	}, "/one")

	rc.Navigate("/bills")
	env.Flush()
	if rc.Path(rx.Untracked()) != "/recurring" || !strings.Contains(dom.Text(), "Recurring") {
		t.Fatalf("moved redirect failed: path=%q text=%q", rc.Path(rx.Untracked()), dom.Text())
	}
	if frameDisposed != 1 {
		t.Fatalf("previous frame leaked across guard redirect: disposed=%d", frameDisposed)
	}
}

func TestOldPageShortcutsAreRemovedOnNavigation(t *testing.T) {
	oneHits, twoHits := 0, 0
	frame := func(_ context.Context, _ *router.Context, outlet h.Node) h.Node { return h.Main(outlet) }
	one := func(_ context.Context, _ *router.Context) h.Node {
		return h.Div(h.Shortcut("n", func(h.Event) { oneHits++ }), h.H1(h.T("One")))
	}
	two := func(_ context.Context, _ *router.Context) h.Node {
		return h.Div(h.Shortcut("n", func(h.Event) { twoHits++ }), h.H1(h.T("Two")))
	}

	env, dom, rc := mountTestApp(t, frame, []page{
		{id: "one", path: "/one", page: one},
		{id: "two", path: "/two", page: two},
	}, "/one")

	dom.DispatchDocumentEventData("keydown", testkit.EventData{Key: "n"})
	env.Flush()
	if oneHits != 1 || twoHits != 0 {
		t.Fatalf("on /one: oneHits=%d twoHits=%d", oneHits, twoHits)
	}

	rc.Navigate("/two")
	env.Flush()
	dom.DispatchDocumentEventData("keydown", testkit.EventData{Key: "n"})
	env.Flush()
	if oneHits != 1 || twoHits != 1 {
		t.Fatalf("on /two: oneHits=%d twoHits=%d (old shortcut must not fire)", oneHits, twoHits)
	}
}

func TestGateAndSavingHidePageWhileBlocked(t *testing.T) {
	locked := rx.New(true)
	pageBuilds := 0
	base := func(_ context.Context, _ *router.Context, outlet h.Node) h.Node { return h.Main(outlet) }
	one := func(_ context.Context, _ *router.Context) h.Node {
		pageBuilds++
		return h.H1(h.T("Secret Ledger"))
	}
	two := func(_ context.Context, _ *router.Context) h.Node {
		pageBuilds++
		return h.H1(h.T("Second Page"))
	}

	// Live gate lock -> unlock -> navigate -> re-lock flow.
	env, dom, rc := mountTestApp(t, gate.Frame(gate.Options{Locked: locked.Get}, base), []page{
		{id: "one", path: "/one", page: one},
		{id: "two", path: "/two", page: two},
	}, "/one")
	if pageBuilds != 0 || strings.Contains(dom.Text(), "Secret Ledger") {
		t.Fatalf("page mounted while locked: builds=%d text=%q", pageBuilds, dom.Text())
	}

	locked.Set(false)
	env.Flush()
	if pageBuilds != 1 || !strings.Contains(dom.Text(), "Secret Ledger") {
		t.Fatalf("page did not mount after unlocking: builds=%d text=%q", pageBuilds, dom.Text())
	}

	rc.Navigate("/two")
	env.Flush()
	if pageBuilds != 2 || !strings.Contains(dom.Text(), "Second Page") {
		t.Fatalf("navigation after unlock failed: builds=%d text=%q", pageBuilds, dom.Text())
	}

	locked.Set(true)
	env.Flush()
	if strings.Contains(dom.Text(), "Second Page") {
		t.Fatalf("page remained visible after locking: text=%q", dom.Text())
	}

	// saving.Frame hides the shell and page while unopened, and shows them once open.
	for _, tc := range []struct {
		name     string
		state    settings.SavingState
		wantPage bool
	}{
		{"unopened", settings.SavingUnopened, false},
		{"quiet", settings.SavingQuiet, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			builds := 0
			status := rx.New(settings.SavingStatus{State: tc.state, Trouble: settings.TroubleUnread})
			mux := router.New()
			mountPages(mux, saving.Frame(saving.Options{Status: status.Get}, base), []page{
				{id: "one", path: "/one", page: func(_ context.Context, _ *router.Context) h.Node {
					builds++
					return h.H1(h.T("Secret Ledger"))
				}},
			})
			ui := app.New(mux,
				app.WithI18n(i18n.Config{DefaultLocale: "en", Supported: []string{"en"}, Bundle: design.Bundle(shell.Copy, saving.Copy)}),
				app.WithSetup(func(ctx context.Context) context.Context {
					return design.Provide(ctx, &design.Runtime{Commits: rx.New(uint64(0))})
				}),
			)
			html := testkit.RenderSSR(t, ui, "/one").HTML
			got := strings.Contains(html, "Secret Ledger")
			if got != tc.wantPage || (builds > 0) != tc.wantPage {
				t.Fatalf("state=%v: gotPage=%v builds=%d want=%v", tc.state, got, builds, tc.wantPage)
			}
		})
	}
}

func TestKeyedMountHandlesFragmentsAndNestedControlFlow(t *testing.T) {
	mounts := map[string]int{}
	cleanups := map[string]int{}
	count := func(name string, build func(context.Context, *router.Context) h.Node) router.PageFunc {
		return func(ctx context.Context, rc *router.Context) h.Node {
			mounts[name]++
			rx.OnCleanup(ctx, func() { cleanups[name]++ })
			return build(ctx, rc)
		}
	}
	frame := func(_ context.Context, _ *router.Context, outlet h.Node) h.Node {
		return h.Main(outlet)
	}
	all := []page{
		{id: "frag", path: "/frag", page: count("/frag", func(_ context.Context, rc *router.Context) h.Node {
			return h.Fragment(
				h.H1(h.Text(func(t *rx.Track) string { return "Frag:" + rc.Query(t, "q") })),
				h.Div(h.T("Drawer")),
			)
		})},
		{id: "nested", path: "/nested", page: count("/nested", func(_ context.Context, _ *router.Context) h.Node {
			return h.Key(rx.Const("inner"), func(_ context.Context, _ string) h.Node {
				return h.Fragment(h.H1(h.T("Nested")), h.Div(h.T("Inner")))
			})
		})},
		{id: "elem", path: "/elem", page: count("/elem", func(_ context.Context, _ *router.Context) h.Node {
			return h.H1(h.T("Elem"))
		})},
	}

	env, dom, rc := mountTestApp(t, frame, all, "/frag")
	if mounts["/frag"] != 1 || cleanups["/frag"] != 0 {
		t.Fatalf("initial /frag: mounts=%v cleanups=%v", mounts, cleanups)
	}

	// Query-only change updates in place without remounting.
	rc.SetQuery("q", "1")
	env.Flush()
	if mounts["/frag"] != 1 || cleanups["/frag"] != 0 || !strings.Contains(dom.Text(), "Frag:1") {
		t.Fatalf("query change on /frag: mounts=%v cleanups=%v text=%q", mounts, cleanups, dom.Text())
	}

	for _, next := range []string{"/nested", "/elem", "/frag"} {
		beforeM, beforeC := mounts[next], cleanups[next]
		rc.Navigate(next)
		env.Flush()
		if mounts[next] != beforeM+1 || cleanups[next] != beforeC {
			t.Fatalf("navigate %s: mounts=%d (want %d) cleanups=%d (want %d)", next, mounts[next], beforeM+1, cleanups[next], beforeC)
		}
	}
	if cleanups["/frag"] != 1 || cleanups["/nested"] != 1 || cleanups["/elem"] != 1 {
		t.Fatalf("unexpected cleanups after full cycle: %v", cleanups)
	}
}
