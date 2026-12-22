// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/id"
	recurringkernel "github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/notificationview"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

type notifProps struct{ App *appstate.App }

const notifFeedPreviewLimit = 12

// notifHeroTitle resolves the pure-Go HeroModel headline key into plain English.
func notifHeroTitle(m notificationview.HeroModel) string {
	switch m.TitleKey {
	case "notifRedesign.heroCriticalTitle",
		"notifRedesign.heroWarningTitle",
		"notifRedesign.heroActiveTitle",
		"notifRedesign.heroWatchingTitle":
		return uistate.T(m.TitleKey, m.TitleCount)
	default:
		return uistate.T(m.TitleKey)
	}
}

func notifStatusHeroTone(tone string) string {
	switch tone {
	case notificationview.HeroDanger:
		return uiw.StatusHeroDanger
	case notificationview.HeroWarn:
		return uiw.StatusHeroWarn
	case notificationview.HeroPositive:
		return uiw.StatusHeroPositive
	case notificationview.HeroAccent:
		return uiw.StatusHeroAccent
	default:
		return uiw.StatusHeroNeutral
	}
}

func notifPipelineTone(tone string) string {
	switch tone {
	case notificationview.NodeDanger:
		return uiw.PipelineDanger
	case notificationview.NodeWarn:
		return uiw.PipelineWarn
	case notificationview.NodePositive:
		return uiw.PipelinePositive
	case notificationview.NodeAccent:
		return uiw.PipelineAccent
	default:
		return uiw.PipelineNeutral
	}
}

// --- notif-summary ---------------------------------------------------------------

// notifSummaryWidget renders the redesigned StatusHero + 3-node Pipeline +
// separated bulk-action row and filter ControlStrip for the active triage
// bucket (Needs you or Watching). It stamps last-seen once on mount without
// altering individual read states.
func notifSummaryWidget(props notifProps) ui.Node {
	_ = uistate.UseDataRevision().Get()
	feedAtom := uistate.UseNotifyFeed()
	feed := feedAtom.Get()
	now := time.Now().Unix()

	view := liveNotifyTab(UseNotifyView().Get())
	filter := uistate.UseNotifyFilter()
	memberFilter := uistate.UseNotifyMemberFilter()

	needsBucket := notificationview.Select(feed, now, notificationview.Filter{View: notificationview.ViewNeeds})
	watchingBucket := notificationview.Select(feed, now, notificationview.Filter{View: notificationview.ViewWatching})
	bucket := needsBucket
	if view == notificationview.ViewWatching {
		bucket = watchingBucket
	}

	visible := bucket
	memberID := memberFilter.Get()
	if memberID != "" {
		visible = make([]uistate.FeedItem, 0, len(bucket))
		for _, item := range bucket {
			if item.MatchesMemberFilter(memberID) {
				visible = append(visible, item)
			}
		}
	}

	// Session-stable baseline: captured once on first mount so the catch-up
	// badge doesn't vanish when the open-effect stamps last-seen = now.
	initialSeen := ui.UseMemo(loadLastSeen, "notif-summary-seen-init")
	seen := ui.UseState(initialSeen)
	counts := notificationview.Count(visible, seen.Get())
	newCount, unread := counts.New, counts.Unread
	crit, warn, info := counts.Critical, counts.Warning, counts.Info

	ui.UseEffect(func() func() {
		saveLastSeen(now)
		return nil
	}, "notif-open-once")

	f := filter.Get()
	pick := func(sev string) func() { return func() { filter.Set(sev) } }
	toggle := func(sev string) func() {
		return func() {
			if filter.Get() == sev {
				filter.Set("")
				return
			}
			filter.Set(sev)
		}
	}

	doMarkAllRead := func() {
		items := feedAtom.Get()
		next := make([]uistate.FeedItem, len(items))
		copy(next, items)
		for i := range next {
			next[i].Read = true
		}
		feedAtom.Set(next)
		uistate.PersistNotifyFeed(next)
	}
	doOpenAlertSettings := func() { uistate.OpenGlobalSettingsAt("alerts") }
	doClearAll := func() {
		n := len(feedAtom.Get())
		uistate.ConfirmModalLabeled(uistate.T("notifications.clearAllConfirm", n),
			uistate.T("notifications.clearAll"), true, func(ok bool) {
				if !ok {
					return
				}
				feedAtom.Set(nil)
				uistate.PersistNotifyFeed(nil)
				uistate.PostNotice(uistate.T("notifications.clearedNotice"), false)
			})
	}

	heroModel := notificationview.BuildHeroModel(notificationview.HeroInput{
		View:          view,
		Total:         len(visible),
		Counts:        counts,
		NeedsCount:    len(needsBucket),
		WatchingCount: len(watchingBucket),
	})

	var heroPills []ui.Node
	if len(visible) > 0 {
		if unread > 0 {
			heroPills = append(heroPills, uiw.Pill(uiw.PillProps{
				Label: uistate.T("notifications.unreadCount", unread),
				Tone:  uiw.PillAccent,
			}))
		} else {
			heroPills = append(heroPills, uiw.Pill(uiw.PillProps{
				Label: uistate.T("notifications.allRead"),
				Tone:  uiw.PillPositive,
			}))
		}
	}
	if newCount > 0 && seen.Get() > 0 {
		label := uistate.T("notifications.sinceLastVisitOne")
		if newCount > 1 {
			label = uistate.T("notifications.sinceLastVisit", newCount)
		}
		heroPills = append(heroPills, uiw.Pill(uiw.PillProps{
			Label:  label,
			Tone:   uiw.PillAttention,
			TestID: "notif-catchup-pill",
		}))
	}

	// Primary hero action: when critical items exist, "Review critical (N)" is
	// the single primary CTA; otherwise promote "Mark all read" when unread > 0;
	// when caught up, surface "Alert settings" quietly.
	markAllInHero := false
	settingsInHero := false
	var heroAction ui.Node
	switch {
	case crit > 0:
		heroAction = ui.CreateElement(notifReviewCriticalBtn, notifSevChipProps{
			Count: crit, Active: f == "critical", OnPick: pick("critical"),
		})
	case unread > 0:
		markAllInHero = true
		heroAction = uiw.ActionButton(uiw.ActionButtonProps{
			Label:     uistate.T("notifications.markAllRead"),
			AriaLabel: uistate.T("notifications.markAllReadAria"),
			TestID:    "notif-mark-all-read",
			Kind:      uiw.ActionPrimary,
			Class:     "btn-sm",
			OnClick:   doMarkAllRead,
		})
	default:
		settingsInHero = true
		heroAction = uiw.ActionButton(uiw.ActionButtonProps{
			Label:     uistate.T("notifications.alertSettings"),
			AriaLabel: uistate.T("notifications.alertSettings"),
			TestID:    "notif-alert-settings",
			Kind:      uiw.ActionQuiet,
			Class:     "btn-sm",
			OnClick:   doOpenAlertSettings,
		})
	}

	pipelineNodes := make([]uiw.PipelineNode, 0, len(heroModel.Nodes))
	for _, slot := range heroModel.Nodes {
		pipelineNodes = append(pipelineNodes, uiw.PipelineNode{
			Label:  uistate.T(slot.LabelKey),
			Value:  fmt.Sprintf("%d", slot.Count),
			Detail: uistate.T(slot.DetailKey),
			Tone:   notifPipelineTone(slot.Tone),
		})
	}
	pipeline := uiw.Pipeline(uiw.PipelineProps{
		AriaLabel: uistate.T("notifRedesign.pipelineAria"),
		TestID:    "notif-hero-pipeline",
		Nodes:     pipelineNodes,
	})

	// Secondary bulk actions sit in a calm, separated bar under the pipeline
	// whenever there are alerts in the bucket, keeping destructive Clear all
	// isolated on the trailing edge.
	var bulkBar ui.Node = Fragment()
	if len(bucket) > 0 {
		safeBtns := []ui.Node{}
		if unread > 0 && !markAllInHero {
			safeBtns = append(safeBtns, uiw.ActionButton(uiw.ActionButtonProps{
				Label:     uistate.T("notifications.markAllRead"),
				AriaLabel: uistate.T("notifications.markAllReadAria"),
				TestID:    "notif-mark-all-read",
				Kind:      uiw.ActionQuiet,
				Class:     "btn-sm",
				OnClick:   doMarkAllRead,
			}))
		}
		if !settingsInHero {
			safeBtns = append(safeBtns, uiw.ActionButton(uiw.ActionButtonProps{
				Label:     uistate.T("notifications.alertSettings"),
				AriaLabel: uistate.T("notifications.alertSettings"),
				TestID:    "notif-alert-settings",
				Kind:      uiw.ActionQuiet,
				Class:     "btn-sm",
				OnClick:   doOpenAlertSettings,
			}))
		}
		bulkBar = Div(css.Class("notif-hero-bar"),
			Div(css.Class("notif-hero-safe"), safeBtns),
			uiw.ActionButton(uiw.ActionButtonProps{
				Label:     uistate.T("notifications.clearAll"),
				AriaLabel: uistate.T("notifications.clearAllAria"),
				TestID:    "notif-clear-all",
				Kind:      uiw.ActionDanger,
				Class:     "btn-sm",
				OnClick:   doClearAll,
			}),
		)
	}

	hero := uiw.StatusHero(uiw.StatusHeroProps{
		Tone:     notifStatusHeroTone(heroModel.Tone),
		Title:    notifHeroTitle(heroModel),
		Subtitle: uistate.T(heroModel.SubtitleKey),
		Pills:    heroPills,
		Action:   heroAction,
		Footer:   Fragment(pipeline, bulkBar),
		TestID:   "notif-hero",
	})

	// Keep the filter strip cleanly separated from the StatusHero. Render it
	// whenever the bucket has items OR a member lens is active (so the user can
	// always reset an empty member lens).
	var filterBar ui.Node = Fragment()
	members := props.App.Members()
	if len(bucket) > 0 || memberID != "" {
		chips := []ui.Node{
			ui.CreateElement(notifSevChip, notifSevChipProps{
				Kind: "all", Label: uistate.T("notifications.filterAll"), Count: -1,
				Active: f == "", OnPick: pick(""),
			}),
		}
		if crit > 0 {
			chips = append(chips, ui.CreateElement(notifSevChip, notifSevChipProps{
				Kind: "sev-critical", Label: notifySeverityLabel("critical"), Count: crit,
				Active: f == "critical", OnPick: toggle("critical"),
			}))
		}
		if warn > 0 {
			chips = append(chips, ui.CreateElement(notifSevChip, notifSevChipProps{
				Kind: "sev-warning", Label: notifySeverityLabel("warning"), Count: warn,
				Active: f == "warning", OnPick: toggle("warning"),
			}))
		}
		if info > 0 {
			chips = append(chips, ui.CreateElement(notifSevChip, notifSevChipProps{
				Kind: "sev-info", Label: notifySeverityLabel("info"), Count: info,
				Active: f == "info", OnPick: toggle("info"),
			}))
		}
		filtersArgs := []any{css.Class("notif-summary-filters"), Attr("role", "group"),
			Attr("aria-label", uistate.T("notifications.showLabel"))}
		for _, c := range chips {
			filtersArgs = append(filtersArgs, c)
		}

		var actions []ui.Node
		if len(members) >= 2 {
			actions = append(actions, ui.CreateElement(notifMemberLens, notifMemberLensProps{
				Members:  members,
				Selected: memberID,
				OnPick:   func(id string) { memberFilter.Set(id) },
			}))
		}
		filterBar = Div(css.Class("notif-toolbar"),
			uiw.ControlStrip(uiw.ControlStripProps{
				Controls: []ui.Node{Div(filtersArgs...)},
				Actions:  actions,
			}),
		)
	}

	return Div(css.Class("cf-stack notif-summary-wrap"), Attr("data-testid", "notif-summary"),
		hero,
		filterBar,
	)
}

// notifSevChipProps drives one interactive severity filter chip in the toolbar.
// The parent passes a plain OnPick closure; the chip owns its own event hook.
type notifSevChipProps struct {
	Kind   string // "all" | "sev-critical" | "sev-warning" | "sev-info"
	Label  string
	Count  int // -1 => no count badge (the "All" chip)
	Active bool
	OnPick func()
}

// notifReviewCriticalBtn is the page's primary action while critical alerts
// exist. Clicking narrows the feed to the critical tier.
func notifReviewCriticalBtn(props notifSevChipProps) ui.Node {
	on := ui.UseEvent(Prevent(func() {
		if props.OnPick != nil {
			props.OnPick()
		}
	}))
	return Button(css.Class("btn btn-primary btn-sm notif-review-critical"), Type("button"),
		Attr("data-testid", "notif-review-critical"), Attr("aria-pressed", ariaBool(props.Active)),
		OnClick(on),
		uistate.T("notifications.reviewCritical", props.Count))
}

// notifSevChip renders one filter chip: a severity dot + count + label as a
// pressable toggle.
func notifSevChip(props notifSevChipProps) ui.Node {
	on := ui.UseEvent(Prevent(func() {
		if props.OnPick != nil {
			props.OnPick()
		}
	}))
	cls := "notif-sev-chip " + props.Kind
	if props.Active {
		cls += " is-active"
	}
	args := []any{ClassStr(cls), Type("button"),
		Attr("aria-pressed", ariaBool(props.Active)),
		Attr("data-testid", "notif-filter-"+props.Kind),
		OnClick(on)}
	if props.Kind != "all" {
		args = append(args, Span(css.Class("notif-sev-dot"), Attr("aria-hidden", "true")))
	}
	if props.Count >= 0 {
		args = append(args, Span(css.Class("notif-sev-n"), fmt.Sprintf("%d", props.Count)))
	}
	args = append(args, Span(css.Class("notif-sev-name"), props.Label))
	return Button(args...)
}

// --- notif-list ------------------------------------------------------------------

// notifListWidget renders the redesigned alert feed inside a shared ui.Card +
// ui.SectionHeader, capped with ui.ExpandableList so long queues stay compact
// and scannable while keeping all critical alerts immediately visible.
func notifListWidget(props notifProps) ui.Node {
	_ = uistate.UseDataRevision().Get()
	feedAtom := uistate.UseNotifyFeed()
	filter := uistate.UseNotifyFilter()
	memberFilter := uistate.UseNotifyMemberFilter()
	pr := uistate.UsePrefs().Get()
	feed := feedAtom.Get()
	now := time.Now().Unix()
	view := liveNotifyTab(UseNotifyView().Get())

	bucketAll := notificationview.Select(feed, now, notificationview.Filter{View: view})
	visible := notificationview.Select(feed, now, notificationview.Filter{
		View: view, MemberID: memberFilter.Get(), Severity: filter.Get(),
	})
	uistate.SortForAttention(visible, now)

	undoNode := ui.CreateElement(notifUndoBar, struct{}{})

	if len(visible) == 0 {
		// When a filter (severity or member) narrowed a populated bucket to 0,
		// show a quiet callout explaining why the list is empty. When the whole
		// bucket is empty, the positive/neutral StatusHero above already carries
		// the calm all-clear message, so avoid duplicating a second empty card.
		if filter.Get() != "" || memberFilter.Get() != "" {
			return Div(css.Class("cf-stack"),
				undoNode,
				uiw.Callout(uiw.CalloutProps{
					Tone:   uiw.CalloutInfo,
					Body:   Text(uistate.T("notifications.noneMatch")),
					TestID: "notif-empty-filtered",
				}),
			)
		}
		return undoNode
	}

	groups := notificationview.GroupItems(visible, notifGroupMin)
	members := props.App.Members()
	routes := uistate.NotifyRoutes()

	buildRow := func(it uistate.FeedItem) ui.Node {
		id := it.ID
		isRead := it.Read
		timeStr := relativeTime(it.At, now)
		if timeStr == "" {
			timeStr = pr.FormatDate(time.Unix(it.At, 0))
		}
		if it.DueAt > 0 {
			timeStr = notifyDueLabel(it.DueAt, now, pr)
		}
		return ui.CreateElement(notifyRow, notifyRowProps{
			Members: members,
			NowUnix: now,
			Route:   uistate.RouteForNotifyIDFrom(routes, it.ID),
			Item:    it,
			TimeStr: timeStr,
			OnRead:  func() { uistate.MarkFeedItemRead(id, !isRead) },
			OnDismiss: func() {
				uistate.DismissFeedItem(id)
				uistate.PostNotice(uistate.T("notifications.dismissedNotice"), false)
			},
			OnSnoozeFor: func(days int) { uistate.SnoozeFeedItem(id, time.Now().Unix()+int64(days)*86400) },
			OnResolve:   func(r uistate.Resolution) { resolveNotification(id, r) },
		})
	}

	rows := make([]ui.Node, 0, len(groups))
	for _, group := range groups {
		group := group
		var node ui.Node
		if group.Kind == "" {
			node = buildRow(group.Items[0])
		} else {
			kind := group.Kind
			node = ui.CreateElement(notifGroupRow, notifGroupRowProps{
				Kind: kind, Severity: group.Items[0].Severity,
				Summary: notifyGroupSummary(kind, len(group.Items)), Count: len(group.Items),
				Items: group.Items, RenderItem: buildRow,
				OnDismissAll: func() {
					uistate.RemoveFeedItems(func(fi uistate.FeedItem) bool { return notificationview.Kind(fi.ID) == kind })
				},
			})
		}
		rows = append(rows, WithKey(node, group.Key()))
	}

	feedTitle := uistate.T("notifRedesign.feedTitleNeeds")
	feedSub := uistate.T("notifRedesign.feedSubNeeds")
	if view == notificationview.ViewWatching {
		feedTitle = uistate.T("notifRedesign.feedTitleWatching")
		feedSub = uistate.T("notifRedesign.feedSubWatching")
	}

	badgeLabel := fmt.Sprintf("%d", len(visible))
	if len(visible) != len(bucketAll) && len(bucketAll) > 0 {
		badgeLabel = uistate.T("notifRedesign.showingCount", len(visible), len(bucketAll))
	}

	feedCard := uiw.Card(uiw.CardProps{
		Header: uiw.SectionHeader(uiw.SectionHeaderProps{
			Title:        feedTitle,
			Subtitle:     feedSub,
			HeadingLevel: 3,
			Badge:        uiw.Pill(uiw.PillProps{Label: badgeLabel, Tone: uiw.PillNeutral}),
		}),
		Body: uiw.ExpandableList(uiw.ExpandableListProps{
			Items:         rows,
			Limit:         notifFeedPreviewLimit,
			ShowMoreLabel: notifShowMore,
			ShowLessLabel: uistate.T("notifRedesign.showLess"),
			ListClass:     "notif-list",
			TestID:        "notif-list-more",
		}),
	})

	return Div(css.Class("cf-stack"),
		undoNode,
		feedCard,
	)
}

// notifUndoBar offers one-level undo for the most recently dismissed
// notification inside a shared ui.Callout banner.
func notifUndoBar(props struct{}) ui.Node {
	_ = uistate.UseNotifyFeed().Get()
	doUndo := func() {
		if uistate.UndoLastFeedDismiss() {
			uistate.PostNotice(uistate.T("notifications.undoRestored"), false)
		}
	}
	if !uistate.HasUndoableFeedDismiss() {
		return Fragment()
	}
	return Div(css.Class("cf-reveal"), Attr("data-testid", "notif-undo-bar"),
		uiw.Callout(uiw.CalloutProps{
			Tone: uiw.CalloutInfo,
			Live: uiw.CalloutLiveStatus,
			Body: Text(uistate.T("notifications.undoPrompt")),
			Action: uiw.ActionButton(uiw.ActionButtonProps{
				Label:   uistate.T("notifications.undoAction"),
				TestID:  "notif-undo-dismiss",
				Kind:    uiw.ActionQuiet,
				Class:   "btn-sm",
				OnClick: doUndo,
			}),
		}),
	)
}

// resolveNotification performs an alert's direct resolution and dismisses it
// (C409).
func resolveNotification(feedID string, r uistate.Resolution) {
	app := appstate.Default
	if app == nil || !r.Resolvable() {
		return
	}
	switch r.Kind {
	case uistate.ResolveBillPaid:
		if !doRecurring(func(ctx context.Context, api recurringkernel.API) error {
			_, err := api.MarkPaid(ctx, r.EntityID, r.Occurrence)
			return err
		}) {
			return
		}
		uistate.PostNotice(uistate.T("notifications.resolvedPaid"), false)
	case uistate.ResolveBalanceConfirmed:
		if err := app.TouchAccountBalance(r.EntityID, time.Now()); err != nil {
			uistate.PostNotice(err.Error(), true)
			return
		}
		uistate.PostNotice(uistate.T("notifications.resolvedUpdated"), false)
	case uistate.ResolveTaskDone:
		if err := app.CompleteTask(r.EntityID, id.New(), time.Now()); err != nil {
			uistate.PostNotice(err.Error(), true)
			return
		}
		uistate.PostNotice(uistate.T("notifications.resolvedDone"), false)
	default:
		return
	}
	uistate.DismissFeedItem(feedID)
	uistate.BumpDataRevision()
}
