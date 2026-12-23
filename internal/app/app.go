// SPDX-License-Identifier: MIT

//go:build js && wasm

// Package app wires routing and the application shell together and mounts the
// CashFlux SPA into the host page. Screen content lives in internal/screens.
package app

import (
	"context"
	"strings"
	"syscall/js"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/bootready"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/memberrole"
	"github.com/monstercameron/CashFlux/internal/pages"
	"github.com/monstercameron/CashFlux/internal/rpcworker"
	"github.com/monstercameron/CashFlux/internal/screens"
	"github.com/monstercameron/CashFlux/internal/smartengine"
	"github.com/monstercameron/CashFlux/internal/styles"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/CashFlux/internal/widgetcatalog"
	"github.com/monstercameron/GoWebComponents/v8/router"
	"github.com/monstercameron/GoWebComponents/v8/ui"
	"github.com/monstercameron/GoWebComponents/v8/utils"
)

// liveCustomPageSlug reads the current custom-page slug from location.pathname at
// render time, rather than capturing it in the route's View closure. This is the
// fix for navigating *between* two custom pages: every "/p/:slug" View closure is
// created at the same source line, so they share a function code-pointer and the
// reconciler treats them as the same component — reusing the FIRST one, which had
// the old slug captured. Reading the slug live makes the closure body identical
// for every page, so it always renders the page the URL currently points at.
func liveCustomPageSlug() string {
	loc := js.Global().Get("location")
	if !loc.Truthy() {
		return ""
	}
	logical := uistate.LogicalPath(loc.Get("pathname").String()) // strip any base prefix
	const pfx = "/p/"
	if !strings.HasPrefix(logical, pfx) {
		return ""
	}
	s := logical[len(pfx):]
	if i := strings.IndexByte(s, '/'); i >= 0 {
		s = s[:i]
	}
	return s
}

// routeTabParam extracts the `:tab` segment from router attrs when present, and
// falls back to reading location.pathname directly after prefix (e.g. "/reports/").
// GWC's history router does not populate route params in attrs for pattern
// callbacks, so reading location.pathname ensures Sync*Tab receives the real
// tab slug instead of "" (which would otherwise reset to the default tab).
func routeTabParam(attrs router.Attrs, prefix string) string {
	if tab, ok := attrs["tab"].(string); ok && strings.TrimSpace(tab) != "" {
		return tab
	}
	loc := js.Global().Get("location")
	if !loc.Truthy() {
		return ""
	}
	logical := uistate.LogicalPath(loc.Get("pathname").String())
	if rest, ok := strings.CutPrefix(logical, prefix); ok {
		if slash := strings.IndexByte(rest, '/'); slash >= 0 {
			rest = rest[:slash]
		}
		return rest
	}
	return ""
}

// liveSettingsTab reads the current settings tab from location.pathname at
// render time, the same live-read pattern liveCustomPageSlug uses and for the
// same reason: "/settings/:tab" is one registered route pattern shared by
// every tab, so its View closure is the same function code-pointer for all of
// them — the reconciler would otherwise treat navigating between two tabs as
// "the same component" and never see the new value if it were captured once.
// Returns "" for the bare "/settings" path (no tab segment) so the caller can
// tell "redirect to a default tab" apart from "show tab X".
func liveSettingsTab() string {
	loc := js.Global().Get("location")
	if !loc.Truthy() {
		return ""
	}
	logical := uistate.LogicalPath(loc.Get("pathname").String())
	const pfx = "/settings/"
	if !strings.HasPrefix(logical, pfx) {
		return ""
	}
	s := logical[len(pfx):]
	if i := strings.IndexByte(s, '/'); i >= 0 {
		s = s[:i]
	}
	return s
}

// Run initializes app state, builds the router, registers every screen wrapped
// in the shell, mounts the app, and blocks the wasm runtime so the page stays
// interactive.
func Run() {
	bootTiming := newStartupTimer()
	bootTiming.BeginPhase("entryToStylesMs")
	utils.DisableAllDebug()
	_, rpcWorkerStartErr := rpcworker.StartDefault()

	// Install the app design system (the former index.html <style> blocks, now authored
	// as type-safe Go in internal/styles) into <head> before anything renders, so it is
	// present on first paint and registers ahead of the css utility engine's <style>
	// (preserving cascade order).
	styles.Register()
	bootTiming.EndPhase("entryToStylesMs")

	// Open the IndexedDB-backed storage primitive and migrate any legacy localStorage
	// data into it FIRST — before anything reads persisted state. After this the app
	// depends on no localStorage at all; every Get/Set/Remove routes through SQLite
	// (the dataset) or this store (the dataset blob + bootstrap keys).
	bootTiming.BeginPhase("protectedStorageMs")
	setBootStageStatus("Opening local storage…")
	configureLegacyProfileStorage()
	browserstore.Init()
	awaitProtectedStorageBoot()
	browserstore.RegisterJSBridge() // let vendored JS (music player) persist via IndexedDB too
	configureHostedPrefs()
	bootTiming.EndPhase("protectedStorageMs")

	// Start with an empty in-memory store, then load the user's saved dataset from
	// localStorage (or seed the sample on first run). Logs (os.Stderr) surface in
	// the browser console.
	bootTiming.BeginPhase("appStateWorkspaceAndHydrationMs")
	setBootStageStatus("Loading saved budget…")
	var stateInitErr error
	bootTiming.MeasureDetail("appStateInitMs", func() { stateInitErr = appstate.Init(nil, false) })
	if stateInitErr != nil {
		panic(stateInitErr)
	}
	if rpcWorkerStartErr != nil && appstate.Default != nil {
		appstate.Default.Log().Warn("services worker could not start", "error", rpcWorkerStartErr)
	}
	// Initialize the workspace registry (migrates an existing single dataset into a
	// "Default" workspace). The active workspace's data already lives in the
	// canonical localStorage keys, so hydrateDataset below loads it as usual.
	bootTiming.MeasureDetail("workspacePreparationMs", func() {
		ensureWorkspaceRegistry()
		// Honor the startup-workspace preference before hydrating: if a workspace is
		// pinned, swap its context into the canonical keys so the first paint is the
		// workspace the user chose to open with (no reload needed pre-mount).
		applyStartupWorkspace()
	})
	// Open the IndexedDB artifact store so binary bytes are kept out of the main
	// localStorage JSON blob. This must run before hydrateDataset so the blob store
	// is ready when artifact bytes are migrated on load.
	bootTiming.MeasureDetail("blobStoreInitMs", initBlobStore)
	bootTiming.MeasureDetail("datasetHydrationMs", hydrateOpenedProtectedStorage)
	bootTiming.MeasureDetail("legacyUnlockWaitMs", awaitLegacyDatasetUnlock)
	bootTiming.MeasureDetail("artifactBlobMigrationMs", migrateReferencedArtifactBlobs)
	bootTiming.EndPhase("appStateWorkspaceAndHydrationMs")
	// Restore and refresh the selected account before any identity, sync or watch.
	// Failure leaves household data intact and the connection behind sign-in.
	bootTiming.BeginPhase("sessionBootstrapMs")
	setBootStageStatus("Checking your account…")
	if err := bootstrapSelectedSession(context.Background()); err != nil {
		logSyncError("restore sign-in failed", err)
		setSyncStatus(syncStatus{State: syncStateIdentityUnknown, AuthFailed: true, Message: uistate.T("sync.identityUnknown")})
	}
	bootTiming.EndPhase("sessionBootstrapMs")
	bootTiming.BeginPhase("preMountPreparationMs")
	setBootStageStatus("Preparing your workspace…")
	bootTiming.MeasureDetail("undoBaselineMs", initUndo) // baseline snapshot after hydration (C78)
	if appstate.Default != nil {
		bootTiming.MeasureDetail("auditFeedRestoreMs", appstate.Default.LoadAuditIntoFeed)
	}
	// Seed this device's music resume point from the dataset (e.g. a just-imported
	// workspace) BEFORE mounting, so the player reads the restored point on init.
	seedMusicFromDataset()
	// First-visit-only heads-up that background music defaults on (task #26).
	noticeMusicDefaultOnce()
	hydrateAIKey()
	// Fold any legacy standalone language selection into the loaded dataset (the single
	// source of truth). Only safe when the dataset is actually loaded — for an encrypted
	// dataset still awaiting unlock, defer to hydrateFromPasscode so a later ImportJSON
	// can't clobber the migrated value.
	if pendingEnvelopeRaw == "" {
		uistate.MigrateLegacyLanguage()
	}
	// Populate the lock-screen "quote of the day" cache on boot when unlocked (or
	// when a remembered on-device key is available while locked), so the lock screen
	// shows a fresh AI quote next time rather than the static fallback.
	refreshDailyLockQuote()
	bootTiming.EndPhase("preMountPreparationMs")
	// Re-apply any standing recurring budget covers whose period has rolled over.
	bootTiming.BeginPhase("recurringCoversMs")
	applyRecurringCovers()
	bootTiming.EndPhase("recurringCoversMs")

	// Apply saved appearance preferences (theme/accent/density) before mounting,
	// so the first paint matches the user's choice instead of flashing defaults.
	bootTiming.BeginPhase("preMountAppearanceAndRoutesMs")
	uistate.ApplyPrefs(uistate.LoadPrefs())
	// Then apply the design-token theme (B20) on top: it sets the full token set
	// (surfaces, border, text, accent, radius, fonts, scale) as CSS custom
	// properties. With no saved custom theme this is migrated from the same prefs,
	// so it reproduces the default appearance until the user edits a token.
	uistate.ApplyTheme(uistate.LoadTheme())
	// Register any uploaded custom fonts (@font-face) so a theme that selects one
	// can use it from the first paint.
	uistate.ApplyFonts(uistate.LoadFonts())
	// Reflect the saved dashboard banner (gradient or uploaded image).
	uistate.ApplyBanner(uistate.LoadBanner())

	// Derive the URL sub-path the app is served under (e.g. "/CashFlux" on a
	// GitHub Pages project site) from the <base href> index.html set, so routes
	// register and navigate with that prefix (B30). At the server root the prefix
	// is "" and every RoutePath call is a no-op.
	uistate.InitRouteBase()

	r := router.NewHistoryRouter(router.RouterOptions{DefaultRoute: uistate.RoutePath("/")})
	// Register every screen at its (base-prefixed) path, each wrapped in the Shell
	// chrome. This is deliberately FLAT per-route registration: the history router
	// only stacks a parent into the render when that parent is registered as a
	// layout (router.Options{Layout:true}), and none here are — so each path
	// resolves to exactly one Shell, no nested-outlet wiring and no duplicated
	// chrome. A Layout/outlet structure was tried but left most rail items
	// un-navigable (child routes rendered outside the Shell / into a missing
	// outlet); reverted. Guarded by screens.TestRailRoutesResolve so a route can't
	// silently fall through to the "*" catch-all again.
	for _, route := range screens.All() {
		route := route // capture per iteration
		r.Register(uistate.RoutePath(route.Path), func(router.Attrs) *router.Element {
			activePath := route.Path
			contentKey := ""
			if route.Path == "/assistant" || route.Path == "/insights" || route.Path == "/smart" {
				activePath = "/assistant"
				contentKey = "/assistant"
				if route.Path == "/insights" {
					screens.SyncAssistantTab(uistate.AssistantTabInsights)
				} else if route.Path == "/smart" {
					screens.SyncAssistantTab(uistate.AssistantTabAutomations)
				} else {
					screens.SyncAssistantTab(uistate.AssistantTabAsk)
				}
			} else if route.Path == "/notifications" {
				activePath = "/notifications"
				contentKey = "/notifications"
				screens.SyncNotifyView("live")
			} else if route.Path == "/todo" {
				activePath = "/todo"
				contentKey = "/todo"
				screens.SyncTodoView("list")
			} else if route.Path == "/reports" {
				activePath = "/reports"
				contentKey = "/reports"
				screens.SyncReportTab("summary")
			}
			content := ui.CreateElement(Shell, ShellProps{
				Title:      uistate.T(route.Title),
				Subtitle:   uistate.T(route.Subtitle),
				ActivePath: activePath,
				ContentKey: contentKey,
				View:       route.View,
			})
			return ui.CreateElement(HostedAuthGate, HostedAuthGateProps{Content: content})
		})
	}
	// User-authored custom pages all ride one pattern route; the slug resolves the
	// page from app state at render time, so new pages are reachable without
	// re-registering routes (the router can't be mutated after mount).
	r.Register(uistate.RoutePath("/p/:slug"), func(attrs router.Attrs) *router.Element {
		slug, _ := attrs["slug"].(string)
		title := uistate.T("custompage.fallbackTitle")
		if app := appstate.Default; app != nil {
			if p, ok := pages.BySlug(app.CustomPages(), slug); ok {
				title = p.Name
			}
		}
		content := ui.CreateElement(Shell, ShellProps{
			Title:      title,
			ActivePath: "/p/" + slug,
			// Read the slug live (not the captured `slug`) so navigating between two
			// custom pages renders the right one — see liveCustomPageSlug.
			View: func() ui.Node { return screens.CustomPage(liveCustomPageSlug()) },
		})
		return ui.CreateElement(HostedAuthGate, HostedAuthGateProps{Content: content})
	})
	// Reports tabs are real, bookmarkable URLs ("/reports/summary",
	// "/reports/full"). ActivePath and ContentKey stay "/reports" so Shell keeps
	// the Reports hub, sliding ui.TabStrip, masthead hero, and range controls
	// mounted across view switches while SyncReportTab drives the keyed TabPanel.
	r.Register(uistate.RoutePath("/reports/:tab"), func(attrs router.Attrs) *router.Element {
		screens.SyncReportTab(routeTabParam(attrs, "/reports/"))
		content := ui.CreateElement(Shell, ShellProps{
			Title:      uistate.T("nav.reports"),
			Subtitle:   uistate.T("screen.reportsSub"),
			ActivePath: "/reports",
			ContentKey: "/reports",
			View:       screens.Reports,
		})
		return ui.CreateElement(HostedAuthGate, HostedAuthGateProps{Content: content})
	})
	// To-do tabs are real, bookmarkable URLs ("/todo/list", "/todo/board",
	// "/todo/calendar"). ActivePath and ContentKey both stay "/todo" so Shell
	// keeps the To-do hub, its sliding ui.TabStrip, StatusHero, and toolbar
	// mounted across view switches while SyncTodoView drives the keyed TabPanel.
	r.Register(uistate.RoutePath("/todo/:tab"), func(attrs router.Attrs) *router.Element {
		screens.SyncTodoView(routeTabParam(attrs, "/todo/"))
		content := ui.CreateElement(Shell, ShellProps{
			Title:      uistate.T("nav.todo"),
			Subtitle:   uistate.T("screen.todoSub"),
			ActivePath: "/todo",
			ContentKey: "/todo",
			View:       screens.Todo,
		})
		return ui.CreateElement(HostedAuthGate, HostedAuthGateProps{Content: content})
	})
	// Notifications tabs are real, bookmarkable URLs ("/notifications/needs",
	// "/notifications/watching", "/notifications/history"). ActivePath and
	// ContentKey both stay "/notifications" so Shell keeps notifSurfaceShell and
	// its sliding ui.TabStrip mounted across tab switches while SyncNotifyView
	// drives the reactive tab state and keyed panel transition below the strip.
	r.Register(uistate.RoutePath("/notifications/:tab"), func(attrs router.Attrs) *router.Element {
		screens.SyncNotifyView(routeTabParam(attrs, "/notifications/"))
		content := ui.CreateElement(Shell, ShellProps{
			Title:      uistate.T("nav.notifications"),
			Subtitle:   uistate.T("screen.notificationsSub"),
			ActivePath: "/notifications",
			ContentKey: "/notifications",
			View:       screens.NotificationCenter,
		})
		return ui.CreateElement(HostedAuthGate, HostedAuthGateProps{Content: content})
	})
	// Assistant tabs are real, bookmarkable URLs ("/assistant/ask",
	// "/assistant/insights", "/assistant/automations"). ActivePath and ContentKey
	// stay "/assistant" so Shell keeps AssistantHub and its sliding ui.TabStrip
	// mounted across tab switches while SyncAssistantTab drives the reactive tab
	// state and keyed panel transition below the strip.
	r.Register(uistate.RoutePath("/assistant/:tab"), func(attrs router.Attrs) *router.Element {
		screens.SyncAssistantTab(routeTabParam(attrs, "/assistant/"))
		content := ui.CreateElement(Shell, ShellProps{
			Title:      uistate.T("nav.assistant"),
			Subtitle:   uistate.T("screen.assistantSub"),
			ActivePath: "/assistant",
			ContentKey: "/assistant",
			View:       screens.Assistant,
		})
		return ui.CreateElement(HostedAuthGate, HostedAuthGateProps{Content: content})
	})
	// Settings tabs are real, bookmarkable URLs ("/settings/cloud", etc.).
	// ActivePath and ContentKey both stay "/settings" so Shell keeps
	// globalSettingsForm (and its sticky tab strip + sliding .seg-pill
	// highlighter) mounted across tab switches while syncSettingsTab drives the
	// reactive tab change and keyed pane transition below the strip.
	r.Register(uistate.RoutePath("/settings/:tab"), func(attrs router.Attrs) *router.Element {
		syncSettingsTab(routeTabParam(attrs, "/settings/"))
		content := ui.CreateElement(Shell, ShellProps{
			Title:      uistate.T("nav.settings"),
			Subtitle:   uistate.T("screen.settingsSub"),
			ActivePath: "/settings",
			ContentKey: "/settings",
			View:       func() ui.Node { return screens.SettingsScreen() },
		})
		return ui.CreateElement(HostedAuthGate, HostedAuthGateProps{Content: content})
	})
	// C290: /privacy is a natural URL (and share-crawler target) for the privacy
	// statement, which lives on the About screen. Register it as an explicit alias
	// to the About view so it renders the About & Privacy page instead of silently
	// falling through the "*" catch-all to the dashboard. Not added to screens.All()
	// so it doesn't create a duplicate nav item; ActivePath points at /about so the
	// rail highlights About.
	r.Register(uistate.RoutePath("/privacy"), func(router.Attrs) *router.Element {
		content := ui.CreateElement(Shell, ShellProps{
			Title:      uistate.T("nav.about"),
			Subtitle:   uistate.T("screen.aboutSub"),
			ActivePath: "/about",
			View:       screens.About,
		})
		return ui.CreateElement(HostedAuthGate, HostedAuthGateProps{Content: content})
	})
	// Unknown paths fall back to the dashboard, still inside the Shell.
	r.Register("*", func(router.Attrs) *router.Element {
		home := screens.All()[0]
		content := ui.CreateElement(Shell, ShellProps{Title: uistate.T(home.Title), Subtitle: uistate.T(home.Subtitle), ActivePath: home.Path, View: home.View})
		return ui.CreateElement(HostedAuthGate, HostedAuthGateProps{Content: content})
	})

	bootTiming.EndPhase("preMountAppearanceAndRoutesMs")
	bootTiming.BeginPhase("routerMountMs")
	r.Mount("#app")
	bootTiming.EndPhase("routerMountMs")
	bootTiming.BeginPhase("postMountWiringMs")
	startRecoveryMaintenance()

	// Wire the dashboard bento drag-reorder coordinator + FLIP reflow animation
	// (the in-Go replacement for the former web/flip.js helper): registers the
	// document-level scroll-lock + drag-retargeting listeners once, now that the DOM
	// host exists.
	uiw.InitBentoCoordinator()

	// C362: hand the pure widget catalog the app's translator, once, so every
	// widget/column/chart label it names resolves through the language setting.
	widgetcatalog.SetTranslator(uistate.T)
	smartengine.SetTranslator(uistate.T)

	// C548: lend the UI's learn-from-corrections tally to the category merge, so
	// merging a duplicate moves what the household taught the app instead of
	// leaving it pointed at a retired id.
	appstate.SetLearnTallyBridge(uistate.LoadLearnTally, uistate.SaveLearnTally)

	// C361: translate the install affordances that live in web/index.html. They
	// are shown by page script after boot and were the last user-facing English
	// the language setting could not reach.
	relabelBootChrome()

	// Intercept same-origin route-link clicks so a raw <a href> navigates in-app
	// (client-side) instead of doing a full page reload — a reload drops the in-memory
	// app-lock passcode and forces a re-unlock. Covers every page's links at once.
	wireAnchorInterceptor()

	// Global keyboard shortcuts (Alt+1..9 → primary nav sections).
	wireKeyboardShortcuts()

	// Keep the top-bar offline indicator in sync with browser connectivity.
	wireOnlineStatus()

	// Boot has already passed the protected-data gate. Arm inactivity locking.
	wireAutoLock()

	// Persist the dataset to localStorage so it survives a reload.
	startDatasetAutosave()
	// Before starting sync: a device arriving with an activation code in its URL
	// (opened from the host's admin console) signs itself in first, so the sync
	// engine comes up already authenticated instead of inert. Redeeming is async;
	// it calls restartBackendSync itself when it lands, so ordering is safe either
	// way — this call just gives it the earliest possible start.
	TryActivationHandoff()
	// Sync starts AFTER the app has settled, not inline with boot.
	//
	// Everything above this line — the wasm instantiating, IndexedDB opening, the
	// dataset importing, the router mounting and rendering — runs on the one thread
	// the browser also needs to complete a WebSocket handshake. Dialling from here
	// meant the tunnel's onopen event queued behind the rest of boot, and on a slow
	// device the 15s dial deadline expired before the event loop got back to it:
	// "WebSocket is closed before the connection is established", then every RPC
	// failing with "while waiting for connections to become ready", then retries
	// competing with the boot they were already losing to.
	//
	// Deferring costs nothing a user can perceive — sync is a background
	// reconciliation, not something anyone waits on — and it lets the first dial
	// start against an idle thread, where 15 seconds is enormously generous instead
	// of marginal.
	afterAppSettles(startBackendSync)
	probeAdminAccess() // non-blocking: sets uistate.AdminConsoleAvailable on HTTP 200

	// Auto-post any due recurring transactions (bills, "pay yourself first")
	// caught up to today, so scheduled money posts the moment the app opens
	// instead of only when the user visits Planning and clicks "Post due". Runs
	// after autosave is armed so the advanced NextDue + new transactions persist
	// immediately (idempotent: NextDue advances past today, so a reopen won't
	// double-post). Boot-safe — a nil/empty store just posts nothing.
	bootTiming.EndPhase("postMountWiringMs")
	bootTiming.BeginPhase("postMountRecurringMs")
	postDueRecurringOnBoot()
	bootTiming.EndPhase("postMountRecurringMs")
	bootTiming.BeginPhase("postMountScheduledWorkflowsMs")
	runDueScheduledWorkflowsOnBoot()
	bootTiming.EndPhase("postMountScheduledWorkflowsMs")
	bootTiming.BeginPhase("postMountBillDueTriggerMs")
	fireBillDueTriggerOnBoot()
	bootTiming.EndPhase("postMountBillDueTriggerMs")

	// Expose the music checkpoint bridge (window.cashfluxMusicSave) for the JS player.
	bootTiming.BeginPhase("postMountTailWiringMs")
	registerMusicBridge()

	// Expose the dataset app-KV bridge (window.cashfluxData*) so the widget-builder
	// canvas shim persists node positions + viewport into the dataset (single source
	// of truth), not a separate browser-store entry.
	registerDatasetKVBridge()

	// Surface "while you were away" reminders (stale balances, bills due soon)
	// once on load, deduped via the persisted delivered log (B19). Boot-safe.
	bootTiming.EndPhase("postMountTailWiringMs")
	bootTiming.BeginPhase("postMountNotificationScheduleMs")
	runNotifyCatchUp()
	bootTiming.EndPhase("postMountNotificationScheduleMs")
	bootTiming.BeginPhase("postMountTailWiringMs")

	// Re-evaluate budget/alert conditions after every user transaction mutation
	// (C122): register an observer so overspend notifications appear immediately
	// after a Quick-Add or delete, not just at next reload. runNotifyCatchUp
	// dedupes by key, so re-running never duplicates already-shown notifications.
	if appstate.Default != nil {
		appstate.Default.OnTxnMutated(func() { runNotifyCatchUp() })
		// Wire the household role guard (R29 / C273): resolve the acting identity's
		// role on every mutation so a member operating the app as a Viewer is held
		// read-only. No selected identity — or an unknown/Owner/Admin one — resolves
		// to RoleOwner (fully permissive), so the default single-user experience is
		// unchanged; only an explicit Viewer identity is restricted.
		appstate.Default.SetActiveRoleFunc(func() domain.MemberRole {
			id := uistate.ActiveIdentityID()
			if id == "" {
				return domain.RoleOwner
			}
			for _, m := range appstate.Default.Members() {
				if m.ID == id {
					return memberrole.Resolve(m)
				}
			}
			return domain.RoleOwner // no match → permissive
		})
		// Persist the Free-feature defaults on first run (C254 / R26). This call
		// is placed here — in the same block where appstate.Default is confirmed
		// non-nil and the store is proven ready — so boot ordering is statically
		// guaranteed: we are already past the store-init seam. The failure mode is
		// benign: if this call were ever skipped, LoadSmartSettings already returns
		// the free-on defaults without persisting (the C254 contract is satisfied
		// via the tier-default path), so no insights are lost.
		uistate.InitSmartSettings()
	}

	// Greet once after a version upgrade with a "what's new" pointer (C326).
	whatsNewToastOnBoot()
	bootTiming.EndPhase("postMountTailWiringMs")

	// Readiness signal: boot (hydrate + seed + mount + all wiring) is complete, the
	// dataset is live in memory and the first screen is on the page. Tests and any
	// external harness can wait on
	// `document.documentElement[data-app-ready="true"]` (or `window.__cashfluxReady`)
	// instead of sleeping on a guessed timeout — the single deterministic gate that
	// the whole regression suite keys off. Harmless in production.
	bootTiming.BeginPhase("readySignalMs")
	bootready.When(shellMounted, afterFrame, func() {
		announceReady()
		bootTiming.EndPhase("readySignalMs")
		bootTiming.Finish()
	})

	utils.WaitForever()
}

// shellMounted reports whether the router has put its first screen on the page.
func shellMounted() bool {
	doc := js.Global().Get("document")
	if !doc.Truthy() {
		return true
	}
	root := doc.Call("getElementById", "app")
	return root.Truthy() && root.Get("firstElementChild").Truthy()
}

// afterFrame runs fn once, after roughly one frame. It uses a timer rather than
// requestAnimationFrame, which a hidden tab pauses.
func afterFrame(fn func()) {
	var cb js.Func
	cb = js.FuncOf(func(js.Value, []js.Value) any {
		cb.Release()
		fn()
		return nil
	})
	js.Global().Call("setTimeout", cb, 16)
}

// announceReady publishes the boot-complete signal.
func announceReady() {
	if doc := js.Global().Get("document"); doc.Truthy() {
		if de := doc.Get("documentElement"); de.Truthy() {
			de.Call("setAttribute", "data-app-ready", "true")
		}
	}
	js.Global().Set("__cashfluxReady", true)
}

// configureLegacyProfileStorage is the sole future ConfigureScope integration
// point. v1 deliberately retains browserstore's legacy local profile. v2 must
// resolve its fixed scope here before Init, rather than inventing an identity.
func configureLegacyProfileStorage() {}

var bootOpenedAfterProtectedError bool

// awaitProtectedStorageBoot runs before any protected preference, workspace or
// dataset read. Nothing resumes until the gate reports a successful unlock.
func awaitProtectedStorageBoot() {
	err := browserstore.InitError()
	if err == nil && browserstore.Durable() {
		if passcode, changed, recoveryErr := recoverSecureLockTransition(); recoveryErr != nil {
			err = recoveryErr
		} else if changed {
			activePasscode = passcode
		}
	}
	if err == nil && !browserstore.Durable() {
		err = errProtectedStorageUnavailable
	}
	resumeProtectedBoot(err, func(err error, resume func()) {
		bootOpenedAfterProtectedError = true
		done := make(chan struct{}, 1)
		showProtectedStorageGate(err, func() { done <- struct{}{} })
		<-done
		resume()
	}, func() {})
	// A migrated v1 lock config predates the secure WDK lifecycle. Ask for its
	// passcode before any financial hydration, then upgrade its wrap explicitly.
	if state := browserstore.SecureKeyState(); state != nil && !state.AppLock && loadAppLock().Active() {
		done := make(chan struct{}, 1)
		showProtectedStorageGate(errLegacyDatasetLocked, func() { done <- struct{}{} })
		<-done
	}
}

// resumeProtectedBoot keeps the continuation behind the gate even for errors
// whose underlying storage/key-service type is not recognized by this build.
func resumeProtectedBoot(err error, gate func(error, func()), resume func()) {
	if err != nil {
		gate(err, resume)
		return
	}
	resume()
}

// awaitLegacyDatasetUnlock handles the inner passcode envelope from v1 only
// after the always-encrypted outer store has opened. Recovery of the WDK alone
// cannot decrypt this older envelope, so it must never be treated as empty data.
func awaitLegacyDatasetUnlock() {
	if pendingEnvelopeRaw == "" {
		return
	}
	if activePasscode != "" {
		done := make(chan error, 1)
		hydrateFromPasscodeThen(activePasscode, func(err error) { done <- err })
		if <-done == nil {
			return
		}
	}
	done := make(chan struct{}, 1)
	showProtectedStorageGate(errLegacyDatasetLocked, func() { done <- struct{}{} })
	<-done
}

// hydrateOpenedProtectedStorage never treats an absent dataset after recovery
// as permission to seed a replacement household. A recovered empty profile
// opens empty; hosted mode still waits for its account's authoritative data.
// When the live dataset record is unreadable or a checkpoint backup/journal
// exists, hydration still runs so recovery can restore from backup or preserve
// the damaged bytes without opening an empty household.
func hydrateOpenedProtectedStorage() {
	if bootOpenedAfterProtectedError && !hasProtectedDatasetState() {
		hydrationSucceeded, hadLocalDataset = true, false
		uistate.SetSampleActive(false)
		initializeHostedHydration(hostedDocument())
		return
	}
	hydrateDataset()
}

func hasProtectedDatasetState() bool {
	for _, key := range []string{datasetStoreKey, datasetCheckpointBackupKey, datasetHeadKey} {
		value, have, err := browserstore.GetSecure(key)
		if err != nil || (have && value != "") {
			return true
		}
	}
	return false
}
