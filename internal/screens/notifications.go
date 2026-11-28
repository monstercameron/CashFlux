// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"fmt"
	"strings"
	"syscall/js"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/notificationview"
	"github.com/monstercameron/CashFlux/internal/notify"
	"github.com/monstercameron/CashFlux/internal/prefs"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/router"
	"github.com/monstercameron/GoWebComponents/v8/state"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// notifGroupMin is the number of same-kind, non-critical notifications above which
// the feed collapses them into one summary row (task: "friendly, never naggy").
// Below this, the individual cards read fine; at or above it, a wall of near-
// identical nags (e.g. eight "needs a balance update" cards) is one tidy card.
const notifGroupMin = 3

// notifyGroupSummary renders the plain-English one-line summary shown on a
// collapsed group ("8 accounts need a balance update"), by rule kind.
func notifyGroupSummary(kind string, n int) string {
	switch kind {
	case "default-stale":
		return uistate.T("notifications.groupStale", n)
	case "default-bill-due":
		return uistate.T("notifications.groupBill", n)
	case "default-budget":
		return uistate.T("notifications.groupBudget", n)
	case "default-low-balance":
		return uistate.T("notifications.groupLowBal", n)
	case "default-large":
		return uistate.T("notifications.groupLarge", n)
	default:
		return uistate.T("notifications.groupGeneric", n)
	}
}

// notifGroupRowProps configure a collapsed group. The item renderer runs only
// when expanded, avoiding hidden row construction during normal feed updates.
type notifGroupRowProps struct {
	Kind         string
	Severity     string
	Summary      string
	Count        int
	Items        []uistate.FeedItem
	RenderItem   func(uistate.FeedItem) ui.Node
	OnDismissAll func()
}

// notifGroupRow renders a run of same-kind notifications as a single collapsed
// card: a severity medallion, the plain-English summary + count, a "Dismiss all",
// and a disclosure that expands to the individual rows. It owns its expanded
// state so the surrounding feed stays a flat list.
func notifGroupRow(props notifGroupRowProps) ui.Node {
	expanded := ui.UseState(false)
	open := expanded.Get()
	toggle := ui.UseEvent(Prevent(func() { expanded.Set(!expanded.Get()) }))
	dismissAll := ui.UseEvent(Prevent(func() {
		if props.OnDismissAll != nil {
			props.OnDismissAll()
		}
	}))

	cardCls := "notif-group " + notifySeverityClass(props.Severity)
	if open {
		cardCls += " is-open"
	}
	discLabel := uistate.T("notifications.groupShow")
	if open {
		discLabel = uistate.T("notifications.groupHide")
	}

	countTone := uiw.PillNeutral
	switch props.Severity {
	case "critical":
		countTone = uiw.PillDanger
	case "warning":
		countTone = uiw.PillAttention
	case "info":
		countTone = uiw.PillAccent
	}

	head := Div(css.Class("notif-group-head"),
		Button(css.Class("notif-group-toggle"), Type("button"),
			Attr("data-testid", "notif-group-toggle-"+props.Kind),
			Attr("aria-expanded", ariaBool(open)),
			Attr("aria-label", uistate.T("notifications.groupExpandAria", props.Count)),
			OnClick(toggle),
			Div(css.Class("notif-badge"), Attr("aria-hidden", "true"),
				uiw.Icon(notifySeverityIcon(props.Severity), css.Class(tw.W4, tw.H4))),
			Div(css.Class("notif-group-body-text"),
				Div(css.Class("notif-group-title-row"),
					Span(css.Class("notif-group-summary"), props.Summary),
					uiw.Pill(uiw.PillProps{Label: fmt.Sprintf("%d", props.Count), Tone: countTone}),
				),
				Span(css.Class("notif-group-hint"), uistate.T("notifications.groupHint")),
			),
			Span(css.Class("notif-group-disc"), discLabel,
				uiw.Icon(icon.ChevronDown, css.Class(tw.W4, tw.H4))),
		),
		Button(css.Class("notif-icon-btn notif-dismiss"), Type("button"),
			Attr("data-testid", "notif-group-dismiss-"+props.Kind),
			Attr("aria-label", uistate.T("notifications.groupDismissAll")),
			Title(uistate.T("notifications.groupDismissAll")),
			OnClick(dismissAll), uiw.Icon(icon.Close, css.Class(tw.W4, tw.H4))),
	)

	var body ui.Node = Fragment()
	if open && props.RenderItem != nil {
		body = Div(css.Class("notif-group-list cf-reveal"), Attr("role", "list"),
			MapKeyed(props.Items, func(item uistate.FeedItem) any { return item.ID }, props.RenderItem))
	}

	return Div(ClassStr(cardCls), Attr("role", "listitem"), Attr("data-testid", "notif-group-"+props.Kind),
		head, body,
	)
}

// The last-seen stamp moved to uistate (UseNotifyLastSeen and friends) so the
// shell's bell badge can share it — see QA CF-04.

// UseNotifyView is the shared triage-view selector for the Notifications
// surface. It has three values:
//
//   - "live"     — the "Needs you" queue (default): critical + warning items
//     that ask for a decision or an action.
//   - "watching" — the calm remainder (info notes, reminders, digests).
//   - "history"  — the persisted archive.
//
// The default is "live" (Needs you) so opening the center shows a short list of
// what actually wants the user, not a punishing wall of every alert ever fired.
// Read by notifSurfaceShell and by the summary/list widgets (to partition the
// feed). The "live" value is kept (rather than renamed to "needs") so the
// long-standing notif-view-live testid keeps addressing the default tab.
func UseNotifyView() state.Atom[string] { return state.UseAtom("notify:view", notificationview.ViewNeeds) }

var (
	capturedNotifyView state.Atom[string]
	notifyViewCaptured bool
)

// SyncNotifyView updates the live Notifications tab atom from a router callback
// or tab click so notifSurfaceShell re-renders cleanly while staying mounted
// under ContentKey "/notifications".
func SyncNotifyView(tab string) {
	norm := notificationview.NormalizeNotifyTab(tab)
	if notifyViewCaptured && capturedNotifyView.Get() != norm {
		capturedNotifyView.Set(norm)
	}
}

func currentNotifyLogicalPath() string {
	loc := js.Global().Get("location")
	if !loc.Truthy() {
		return ""
	}
	return uistate.LogicalPath(loc.Get("pathname").String())
}

func liveNotifyTab(atomVal string) string {
	if tab, explicit := notificationview.ParseNotifyTabPath(currentNotifyLogicalPath()); explicit {
		return tab
	}
	return notificationview.NormalizeNotifyTab(atomVal)
}

func notifTabJob(tab string) string {
	switch notificationview.NormalizeNotifyTab(tab) {
	case notificationview.ViewWatching:
		return uistate.T("notifRedesign.jobWatching")
	case notificationview.ViewHistory:
		return uistate.T("notifRedesign.jobHistory")
	default:
		return uistate.T("notifRedesign.jobNeeds")
	}
}

// notifSurfaceShellProps carries the app handle plus the live surface renderer
// so the shell swaps between Needs you, Watching, and History with smooth
// keyed tab panel transitions.
type notifSurfaceShellProps struct {
	App        *appstate.App
	Live       ui.Node
	RenderLive func() ui.Node
}

type notifTabBodyProps struct {
	App        *appstate.App
	Tab        string
	PanelClass string
	Live       ui.Node
	RenderLive func() ui.Node
}

// notifTabBody renders the active Notifications tab inside the shared
// directional TabPanel container under a per-tab key so each tab replays its
// entrance animation cleanly while keeping the TabStrip mounted above.
func notifTabBody(props notifTabBodyProps) ui.Node {
	var body ui.Node
	if props.Tab == notificationview.ViewHistory {
		body = ui.CreateElement(notificationHistoryView, notifHistoryProps{App: props.App})
	} else if props.RenderLive != nil {
		body = props.RenderLive()
	} else {
		body = props.Live
	}
	return uiw.TabPanel(uiw.TabPanelProps{
		Class:  props.PanelClass,
		TestID: "notif-tab-panel",
		Tab:    props.Tab,
		Body:   body,
	})
}

// notifSurfaceShell wraps the Notifications surface with a URL-driven sliding
// ui.TabStrip (Needs you / Watching / History) and directional TabPanel
// transitions. On mount it folds the current live feed into the archive so past
// alerts accumulate — idempotent, since the seam dedupes by feed ID.
func notifSurfaceShell(props notifSurfaceShellProps) ui.Node {
	view := UseNotifyView()
	capturedNotifyView = view
	notifyViewCaptured = true
	atomVal := view.Get()

	// Fill the archive from the live feed whenever the surface mounts.
	ui.UseEffect(func() func() {
		uistate.SyncFeedToArchive()
		return nil
	}, "notif-archive-sync")

	// Canonicalize bare /notifications or legacy /notifications/live to
	// /notifications/needs without clobbering a newer navigation.
	ui.UseEffect(notificationview.DefaultNotifyTabRedirect(currentNotifyLogicalPath, uistate.NavigateTo),
		"notif-default-tab-redirect")

	selected := liveNotifyTab(atomVal)

	// Keep the shared notify:view atom synchronized with direct URL loads
	// (e.g. cold navigation to /notifications/watching) so summary and list
	// widgets always filter for the active tab.
	ui.UseEffect(func() func() {
		if view.Get() != selected {
			view.Set(selected)
		}
		return nil
	}, selected)

	prevTabRef := ui.UseRef("")
	panelClassRef := ui.UseRef("cf-tab-panel is-enter-fade")
	if prevTabRef.Get() != selected {
		panelClassRef.Set(uiw.TabPanelClass(notificationview.TabOrder, prevTabRef.Get(), selected))
		prevTabRef.Set(selected)
	}

	tabBar := Div(css.Class("notif-hub-header"),
		uiw.TabStrip(uiw.TabStripProps{
			Label:      uistate.T("notifications.triageViewLabel"),
			Selected:   selected,
			TestID:     "notif-tabs",
			ClassParts: []any{"notif-tab-strip", tw.Mt2, tw.Pb2, tw.BorderB, tw.BorderLine},
			OnSelect: func(value string) {
				norm := notificationview.NormalizeNotifyTab(value)
				if doc := js.Global().Get("document"); doc.Truthy() {
					if main := doc.Call("getElementById", "main"); main.Truthy() && main.Get("scrollTop").Float() > 0 {
						main.Set("scrollTop", 0)
					}
				}
				if view.Get() != norm {
					view.Set(norm)
				}
				if notificationview.IsNotificationsPath(currentNotifyLogicalPath()) {
					uistate.NavigateTo(notificationview.NotifyTabPath(norm))
				}
			},
			Options: []uiw.SegOption{
				{Value: notificationview.ViewNeeds, Label: uistate.T("notifications.triageNeedsYou"), TestID: "notif-view-live"},
				{Value: notificationview.ViewWatching, Label: uistate.T("notifications.triageWatching"), TestID: "notif-view-watching"},
				{Value: notificationview.ViewHistory, Label: uistate.T("notifHistory.history"), TestID: "notif-view-history"},
			},
		}),
		P(css.Class("notif-tab-job"), Attr("data-testid", "notif-tab-job"),
			notifTabJob(selected)),
	)

	return Div(css.Class("cf-tab-view nhx-surface"), Attr("data-testid", "notif-hub"),
		tabBar,
		WithKey(
			ui.CreateElement(notifTabBody, notifTabBodyProps{
				App:        props.App,
				Tab:        selected,
				PanelClass: panelClassRef.Get(),
				Live:       props.Live,
				RenderLive: props.RenderLive,
			}),
			"notif-body-"+selected,
		),
	)
}

// routeForNotify resolves a notification's link from the persisted route config
// (uistate.NotifyRoutes — a store-backed, runtime-editable table, defaults seeded on
// first read), matched by the item's ID prefix. Empty = not clickable.
func routeForNotify(it uistate.FeedItem) string {
	return uistate.RouteForNotifyID(it.ID)
}

// notifySeverityRank orders severities for the prioritized feed: critical above
// warning above everything else (info / reminders). Higher = more urgent.
func notifySeverityRank(sev string) int {
	switch sev {
	case "critical":
		return 3
	case "warning":
		return 2
	default:
		return 1
	}
}

// notifySeverityClass maps a severity to its card modifier class.
func notifySeverityClass(sev string) string {
	switch sev {
	case "critical":
		return "sev-critical"
	case "warning":
		return "sev-warning"
	default:
		return "sev-info"
	}
}

// notifySeverityIcon is the glyph shown in a notification's severity medallion.
func notifySeverityIcon(sev string) icon.Name {
	switch sev {
	case "critical":
		return icon.AlertTriangle
	case "warning":
		return icon.AlertCircle
	default:
		return icon.Bell
	}
}

// notifySeverityLabel is the accessible text label for a severity (color is never
// the only cue — WCAG 1.4.1).
func notifySeverityLabel(sev string) string {
	switch sev {
	case "critical":
		return uistate.T("notifications.sevCritical")
	case "warning":
		return uistate.T("notifications.sevWarning")
	default:
		return uistate.T("notifications.sevInfo")
	}
}

// relativeTime renders a compact "how long ago" for a feed item. It returns "" for
// anything older than a week so the caller falls back to an absolute date, and treats
// a future/just-arrived stamp as "just now".
func relativeTime(at, now int64) string {
	d := now - at
	switch {
	case d < 60:
		return uistate.T("notifications.justNow")
	case d < 3600:
		return uistate.T("notifications.minutesAgo", d/60)
	case d < 86400:
		return uistate.T("notifications.hoursAgo", d/3600)
	case d < 172800:
		return uistate.T("notifications.yesterday")
	case d < 604800:
		return uistate.T("notifications.daysAgo", d/86400)
	default:
		return ""
	}
}

// loadLastSeen / saveLastSeen delegate to the uistate-owned stamp (C271, moved
// for QA CF-04 so the shell bell shares it).
func loadLastSeen() int64   { return uistate.LoadNotifyLastSeen() }
func saveLastSeen(ts int64) { uistate.SetNotifyLastSeen(ts) }

// notifyRowProps are the props for one notification card. Callbacks are plain funcs
// closed over the item ID in the parent; the row wraps them in its OWN On* hooks (at a
// stable depth), never inside the parent's loop (CLAUDE.md "CRITICAL gotchas").
type notifyRowProps struct {
	Item      uistate.FeedItem
	TimeStr   string
	OnRead    func()
	OnDismiss func()
	// OnSnoozeFor snoozes the notification for the given number of days (the
	// row offers 1 / 7 / 30 — "until tomorrow / next week / next month").
	OnSnoozeFor func(days int)
	// OnResolve performs the alert's direct resolution — marking its bill paid,
	// confirming its account balance (C409). Nil when the alert has none, which
	// is what hides the button.
	OnResolve func(uistate.Resolution)
	// Members is the household roster, used only to resolve this alert's member
	// id into a name for the chip (C407). Passed in rather than read from
	// appstate so the row stays a pure function of its props.
	Members []domain.Member
	NowUnix int64
	Route   string
}

// notifyRow renders one notification as a card: a severity medallion (icon) on the left,
// the title (with an unread dot) + body + a "severity · time" foot, and INLINE one-click
// actions on the right (mark read/unread, snooze 1 day, dismiss) — faster than burying
// them in a menu. Read items dim; unread items carry a vivid severity accent — the feed
// reads like a triage log.
// notifyTxnSearchLabel resolves the merchant/description a transaction-scoped
// notification should pre-search the ledger by, so the click lands on that exact
// charge rather than the full list. Empty when the transaction is gone (the caller
// then falls back to a plain page navigation).
func notifyTxnSearchLabel(txnID string) string {
	app := appstate.Default
	if app == nil {
		return ""
	}
	if txn, ok := app.TransactionByID(txnID); ok {
		if label := strings.TrimSpace(txn.Payee); label != "" {
			return label
		}
		return strings.TrimSpace(txn.Desc)
	}
	return ""
}

func notifyRow(props notifyRowProps) ui.Node {
	it := props.Item
	sev := it.Severity
	readLabel := uistate.T("notifications.markRead")
	if it.Read {
		readLabel = uistate.T("notifications.markUnread")
	}
	// Every action's accessible name carries the notification it acts on — a
	// keyboard/screen-reader pass otherwise hears an indistinguishable list of
	// "Mark as read" ×N (2026-07-18 assessment).
	// C362: read the notification's copy through the catalog. An alert fired
	// under one language setting was previously frozen in it forever, because
	// only the finished sentence was stored; it now carries its key and args.
	title := strings.TrimSpace(it.ResolvedTitle())
	// A due-date alert's body is written once, but the obligation keeps aging:
	// re-render a past-due "due in N days" line as overdue wording instead of
	// letting yesterday's bill claim it's still "due in 0 days".
	body := strings.TrimSpace(it.ResolvedBody())
	if title == "" && body != "" {
		title = body
		body = ""
	}
	withTitle := func(action string) string { return action + " — " + title }
	nowUnix := props.NowUnix
	if nowUnix == 0 {
		nowUnix = time.Now().Unix()
	}
	if od := uistate.OverdueDays(it.DueAt, nowUnix); od > 0 {
		if od == 1 {
			body = uistate.T("notifications.overdueOneDay")
		} else {
			body = uistate.T("notifications.overdueDays", od)
		}
	} else if uistate.DueToday(it.DueAt, nowUnix) {
		// Zero days remaining but not yet past — "Due in 0 days" reads wrong; the
		// obligation is simply due today.
		body = uistate.T("notifications.dueToday")
	}

	route := props.Route
	if route == "" && props.NowUnix == 0 {
		route = routeForNotify(it)
	}
	nav := router.UseNavigate()
	txFilter := uistate.UseTxFilter()
	// A notification isn't just about a page — it's about one specific thing on it.
	// So landing filters/flashes that exact item: a flagged charge opens the ledger
	// pre-searched to its merchant; an account or budget alert scrolls to and pulses
	// its own card. Unresolvable targets fall back to a plain page navigation.
	goResource := ui.UseEvent(Prevent(func() {
		if route == "" {
			return
		}
		// Opening a notification resolves it — mark THIS one read (and only this
		// one; the page no longer bulk-marks the inbox on open, QA CF-04).
		uistate.MarkFeedItemRead(it.ID, true)
		switch tgt := notify.ParseTarget(it.ID); tgt.Kind {
		case notify.TargetTxn:
			if label := notifyTxnSearchLabel(tgt.ID); label != "" {
				f := txFilter.Get()
				f.Text = label
				f = f.Normalize()
				txFilter.Set(f)
				uistate.PersistTxFilter(f)
				nav.Navigate(uistate.RoutePath("/transactions"))
				return
			}
		case notify.TargetAccount:
			if route == "/accounts" {
				uistate.SetDeepLinkFocus(`[data-testid="acct-row-` + tgt.ID + `"]`)
			}
		case notify.TargetBudget:
			if route == "/budgets" {
				uistate.SetDeepLinkFocus(`[data-testid="budget-card-` + tgt.ID + `"]`)
			}
		}
		nav.Navigate(uistate.RoutePath(route))
	}))
	// C409: the alert's direct resolution, parsed from its id. Declared at a
	// stable hook position — never inside the conditional that renders it.
	resolution := uistate.ResolutionFor(it.ID)
	onResolve := ui.UseEvent(Prevent(func() {
		if props.OnResolve != nil {
			props.OnResolve(resolution)
		}
	}))
	resolveLabel := notifyResolveLabel(resolution.Kind)
	canResolve := resolution.Resolvable() && props.OnResolve != nil
	onRead := ui.UseEvent(func() {
		if props.OnRead != nil {
			props.OnRead()
		}
	})
	snoozeFor := func(days int) {
		if props.OnSnoozeFor != nil {
			props.OnSnoozeFor(days)
		}
	}
	// One primary action per row (mark read/unread) plus a single ••• overflow that
	// holds the everyday-but-secondary actions — snooze horizons (tomorrow / a week /
	// a month), alert settings, and the destructive dismiss. A row of four repeated
	// icon-only buttons made every alert look equally urgent and read as clutter;
	// promoting one and folding the rest keeps the triage log calm (2026-07-18
	// assessment). The overflow reuses the standard add-menu popover.
	ovfOpen := ui.UseState(false)
	ovfID := ui.UseId()
	toggleOvf := ui.UseEvent(Prevent(func() { ovfOpen.Set(!ovfOpen.Get()) }))
	closeOvf := ui.UseEvent(Prevent(func() { ovfOpen.Set(false) }))
	uiw.DismissPopover(ovfOpen.Get(), ovfID, func() { ovfOpen.Set(false) })
	uiw.AnchorPopover(ovfOpen.Get(), ovfID)
	// C369: snooze is its own visible, labelled control — a clock glyph with a
	// "Snooze" tooltip — rather than being buried in the generic ••• overflow (the
	// reviewer couldn't find it). Its own popover holds the three horizons; the •••
	// overflow now carries only alert settings + the destructive dismiss.
	snzOpen := ui.UseState(false)
	snzID := ui.UseId()
	toggleSnz := ui.UseEvent(Prevent(func() { snzOpen.Set(!snzOpen.Get()) }))
	closeSnz := ui.UseEvent(Prevent(func() { snzOpen.Set(false) }))
	uiw.DismissPopover(snzOpen.Get(), snzID, func() { snzOpen.Set(false) })
	uiw.AnchorPopover(snzOpen.Get(), snzID)
	snooze1 := ui.UseEvent(Prevent(func() { snzOpen.Set(false); snoozeFor(1) }))
	snooze7 := ui.UseEvent(Prevent(func() { snzOpen.Set(false); snoozeFor(7) }))
	snooze30 := ui.UseEvent(Prevent(func() { snzOpen.Set(false); snoozeFor(30) }))
	snzHidden := ""
	if !snzOpen.Get() {
		snzHidden = " hidden-menu"
	}
	ovfSettings := ui.UseEvent(Prevent(func() { ovfOpen.Set(false); uistate.OpenGlobalSettingsAt("alerts") }))
	ovfDismiss := ui.UseEvent(Prevent(func() {
		ovfOpen.Set(false)
		if props.OnDismiss != nil {
			props.OnDismiss()
		}
	}))
	ovfHidden := ""
	if !ovfOpen.Get() {
		ovfHidden = " hidden-menu"
	}
	// Mobile cluster (#75): three icon-only glyphs per row are recognition-
	// dependent on a phone, so under 640px the trio collapses to ONE labeled
	// primary (mark read/unread) plus a labeled overflow menu (snooze horizons,
	// alert settings, dismiss). Hooks are unconditional — CSS decides which
	// cluster shows.
	moreOpen := ui.UseState(false)
	moreID := ui.UseId()
	toggleMore := ui.UseEvent(Prevent(func() { moreOpen.Set(!moreOpen.Get()) }))
	closeMore := ui.UseEvent(Prevent(func() { moreOpen.Set(false) }))
	uiw.DismissPopover(moreOpen.Get(), moreID, func() { moreOpen.Set(false) })
	uiw.AnchorPopover(moreOpen.Get(), moreID)
	onReadM := ui.UseEvent(func() {
		if props.OnRead != nil {
			props.OnRead()
		}
	})
	mSnooze1 := ui.UseEvent(Prevent(func() { moreOpen.Set(false); snoozeFor(1) }))
	mSnooze7 := ui.UseEvent(Prevent(func() { moreOpen.Set(false); snoozeFor(7) }))
	mSnooze30 := ui.UseEvent(Prevent(func() { moreOpen.Set(false); snoozeFor(30) }))
	mDismiss := ui.UseEvent(Prevent(func() {
		moreOpen.Set(false)
		if props.OnDismiss != nil {
			props.OnDismiss()
		}
	}))
	mSettings := ui.UseEvent(Prevent(func() { moreOpen.Set(false); uistate.OpenGlobalSettingsAt("alerts") }))
	moreHidden := ""
	if !moreOpen.Get() {
		moreHidden = " hidden-menu"
	}

	cardCls := "notif " + notifySeverityClass(sev)
	if it.Read {
		cardCls += " is-read"
	} else {
		cardCls += " is-unread"
	}

	var unreadDot ui.Node = Fragment()
	if !it.Read {
		// role="img" so the aria-label is permitted on the span (axe, #67).
		unreadDot = Span(css.Class("notif-dot"), Attr("role", "img"), Attr("aria-label", uistate.T("notifications.unread")))
	}

	// The badge + body is the navigable region: clicking it jumps to the alerting
	// resource (a bill → /bills, a budget → /budgets, …). It's a sibling of the actions
	// so the mark-read / snooze / dismiss buttons don't trigger navigation.
	mainCls := "notif-main"
	if route != "" {
		mainCls += " is-linked"
	}
	mainArgs := []any{ClassStr(mainCls)}
	if route != "" {
		mainArgs = append(mainArgs,
			Attr("role", "button"), Attr("tabindex", "0"),
			Attr("aria-label", uistate.T("notifications.openResource", title)),
			Attr("data-testid", "notif-open-"+it.ID), OnClick(goResource))
	}
	mainArgs = append(mainArgs,
		Div(css.Class("notif-badge"), Attr("aria-hidden", "true"), uiw.Icon(notifySeverityIcon(sev), css.Class(tw.W4, tw.H4))),
		Div(css.Class("notif-body"),
			Div(css.Class("notif-top"),
				unreadDot,
				Span(css.Class("notif-title"), title),
				If(route != "", Span(css.Class("notif-go"), Attr("aria-hidden", "true"), uiw.Icon(icon.ChevronRight, css.Class(tw.W4, tw.H4)))),
			),
			If(body != "", P(css.Class("notif-text"), body)),
			// SM-7: what this alert means and what to do about it, for the one alert
			// in front of you. Smart+ only — the alert's own copy IS the
			// deterministic version, so a rule-based "explanation" would restate it.
			ui.CreateElement(smartExplainBlock, smartExplainProps{
				ID: "notif-" + it.ID, Code: notifyExplainCode, Kind: explainAlert,
				Title: title, Body: body,
			}),
			Div(css.Class("notif-foot"),
				Span(ClassStr("notif-sev-tag "+notifySeverityClass(sev)), notifySeverityLabel(sev)),
				Span(css.Class("notif-sep"), "·"),
				Span(css.Class("notif-time"), props.TimeStr),
				// C407: whose alert this is. Household-wide rows carry no chip —
				// "everyone" is the default, and a chip on every row would be noise
				// that makes the assigned ones harder to spot.
				notifMemberChip(it.MemberID, props.Members),
			),
		),
	)

	return Div(ClassStr(cardCls), Attr("role", "listitem"), Attr("data-testid", "notif-"+it.ID),
		Div(css.Class("notif-content-col"),
			Div(mainArgs...),
			// C408: the evidence, under the claim that rests on it. Closed by default
			// and absent entirely on alerts that carry none. Kept outside .notif-main
			// so opening the drawer never triggers row navigation.
			notifyWhyDrawer(it.ID, it.Reason),
		),
		// ONE primary action, then icon affordances, then a single ••• overflow.
		//
		// C409/C411: when an alert can be RESOLVED, that is the primary — it is
		// the thing the alert exists to get done, and mark-read is a weaker
		// version of the same intent ("I have dealt with this"). Showing both as
		// primaries would put two full-width buttons of equal weight on one row
		// and make the reader choose between them, which is the row-ambiguity
		// C411 is about. Mark-read moves into the ••• for those rows, where it
		// stays keyboard-reachable; on a row with nothing to resolve it is the
		// primary, exactly as before.
		Div(css.Class("notif-actions"),
			IfElse(canResolve,
				Button(css.Class("notif-primary"), Type("button"),
					Attr("data-testid", "notif-resolve-"+it.ID),
					Attr("aria-label", withTitle(resolveLabel)), Title(resolveLabel), OnClick(onResolve),
					uiw.Icon(icon.Check, css.Class(tw.W4, tw.H4)),
					Span(css.Class("notif-primary-label"), resolveLabel)),
				Button(css.Class("notif-primary"), Type("button"), Attr("data-testid", "notif-read-"+it.ID),
					Attr("aria-label", withTitle(readLabel)), Title(readLabel), OnClick(onRead),
					uiw.Icon(icon.Check, css.Class(tw.W4, tw.H4)), Span(css.Class("notif-primary-label"), readLabel))),
			// Visible snooze: a clock glyph with a "Snooze" tooltip, opening the three
			// horizons (tomorrow / next week / next month). No longer buried in •••.
			Div(css.Class("add-wrap"), Attr("id", snzID),
				Button(css.Class("notif-icon-btn"), Type("button"), Attr("data-testid", "notif-snooze-"+it.ID),
					Attr("aria-label", withTitle(uistate.T("notifications.snooze"))), Title(uistate.T("notifications.snooze")),
					Attr("aria-haspopup", "menu"), Attr("aria-expanded", ariaBool(snzOpen.Get())),
					OnClick(toggleSnz), uiw.Icon(icon.Clock, css.Class(tw.W4, tw.H4))),
				Div(ClassStr("add-backdrop"+snzHidden), OnClick(closeSnz)),
				Div(ClassStr("add-menu"+snzHidden), Attr("role", "menu"),
					Button(css.Class("add-item"), Type("button"), Attr("role", "menuitem"),
						Attr("data-testid", "notif-snooze1d-"+it.ID), OnClick(snooze1), uistate.T("notifications.snooze1d")),
					Button(css.Class("add-item"), Type("button"), Attr("role", "menuitem"),
						Attr("data-testid", "notif-snooze1w-"+it.ID), OnClick(snooze7), uistate.T("notifications.snooze1w")),
					Button(css.Class("add-item"), Type("button"), Attr("role", "menuitem"),
						Attr("data-testid", "notif-snooze1m-"+it.ID), OnClick(snooze30), uistate.T("notifications.snooze1m")),
				),
			),
			Div(css.Class("add-wrap"), Attr("id", ovfID),
				Button(css.Class("notif-icon-btn"), Type("button"), Attr("data-testid", "notif-ovf-"+it.ID),
					Attr("aria-label", withTitle(uistate.T("notifications.moreActions"))), Title(uistate.T("notifications.moreActions")),
					Attr("aria-haspopup", "menu"), Attr("aria-expanded", ariaBool(ovfOpen.Get())),
					OnClick(toggleOvf), uiw.Icon(icon.MoreH, css.Class(tw.W4, tw.H4))),
				Div(ClassStr("add-backdrop"+ovfHidden), OnClick(closeOvf)),
				Div(ClassStr("add-menu"+ovfHidden), Attr("role", "menu"),
					// C411: mark-read lives here when a resolve action took the primary
					// slot, so the row still has exactly one full-weight button and the
					// action stays reachable by keyboard.
					If(canResolve, Button(css.Class("add-item"), Type("button"), Attr("role", "menuitem"),
						Attr("data-testid", "notif-read-ovf-"+it.ID),
						Attr("aria-label", withTitle(readLabel)), OnClick(onRead), readLabel)),
					Button(css.Class("add-item"), Type("button"), Attr("role", "menuitem"),
						Attr("data-testid", "notif-settings-"+it.ID), OnClick(ovfSettings), uistate.T("notifications.alertSettings")),
					Button(css.Class("add-item add-item-danger"), Type("button"), Attr("role", "menuitem"),
						Attr("data-testid", "notif-dismiss-"+it.ID), OnClick(ovfDismiss), uistate.T("notifications.dismiss")),
				),
			),
		),
		// Mobile-only actions (#75): a labeled primary + a labeled overflow menu.
		Div(css.Class("notif-actions-m"),
			Button(css.Class("notif-m-primary"), Type("button"), Attr("data-testid", "notif-mread-"+it.ID),
				OnClick(onReadM), uiw.Icon(icon.Check, css.Class(tw.W4, tw.H4)), Span(readLabel)),
			Div(css.Class("add-wrap"), Attr("id", moreID),
				Button(css.Class("notif-icon-btn"), Type("button"), Attr("data-testid", "notif-more-"+it.ID),
					Attr("aria-label", withTitle(uistate.T("notifications.moreActions"))), Title(uistate.T("notifications.moreActions")),
					Attr("aria-haspopup", "menu"), Attr("aria-expanded", ariaBool(moreOpen.Get())),
					OnClick(toggleMore), uiw.Icon(icon.MoreH, css.Class(tw.W4, tw.H4))),
				Div(ClassStr("add-backdrop"+moreHidden), OnClick(closeMore)),
				Div(ClassStr("add-menu"+moreHidden), Attr("role", "menu"),
					Button(css.Class("add-item"), Type("button"), Attr("role", "menuitem"),
						Attr("data-testid", "notif-msnooze1d-"+it.ID), OnClick(mSnooze1), uistate.T("notifications.snooze1d")),
					Button(css.Class("add-item"), Type("button"), Attr("role", "menuitem"),
						Attr("data-testid", "notif-msnooze1w-"+it.ID), OnClick(mSnooze7), uistate.T("notifications.snooze1w")),
					Button(css.Class("add-item"), Type("button"), Attr("role", "menuitem"),
						Attr("data-testid", "notif-msnooze1m-"+it.ID), OnClick(mSnooze30), uistate.T("notifications.snooze1m")),
					Button(css.Class("add-item"), Type("button"), Attr("role", "menuitem"),
						Attr("data-testid", "notif-msettings-"+it.ID), OnClick(mSettings), uistate.T("notifications.alertSettings")),
					Button(css.Class("add-item"), Type("button"), Attr("role", "menuitem"),
						Attr("data-testid", "notif-mdismiss-"+it.ID), OnClick(mDismiss), uistate.T("notifications.dismiss")),
				),
			),
		),
	)
}

// notifyDueLabel stamps a due-dated alert with its DEADLINE rather than with
// when the generator happened to run (C345).
//
// The feed is rebuilt on boot, so every row's fire time was "just now" — a
// column of identical timestamps carrying no information, on the one surface
// whose job is to rank things by how soon they matter. A deadline is what the
// reader is actually deciding against.
func notifyDueLabel(dueAt, now int64, pr prefs.Prefs) string {
	if over := uistate.OverdueDays(dueAt, now); over > 0 {
		return uistate.T("notifications.overdueBy", over)
	}
	day := func(ts int64) int64 { return ts / 86400 }
	switch d := int(day(dueAt) - day(now)); {
	case d <= 0:
		return uistate.T("bills.dueToday")
	case d == 1:
		return uistate.T("bills.dueTomorrow")
	case d <= 30:
		return uistate.T("bills.dueInDays", d)
	default:
		return pr.FormatDate(time.Unix(dueAt, 0))
	}
}

// notifyResolveLabel names the direct action an alert offers (C409).
func notifyResolveLabel(k uistate.ResolveKind) string {
	switch k {
	case uistate.ResolveBillPaid:
		return uistate.T("notifications.resolveMarkPaid")
	case uistate.ResolveBalanceConfirmed:
		return uistate.T("notifications.resolveMarkUpdated")
	case uistate.ResolveTaskDone:
		return uistate.T("notifications.resolveMarkDone")
	}
	return ""
}
