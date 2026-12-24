// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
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
	filter := uistate.UseNotifyFilter()
	memberFilter := uistate.UseNotifyMemberFilter()
	last := useNotifyDismissed()
	view := liveNotifyTab(UseNotifyView().Get())
	lens := notifyLens()

	// What is new stays new while the page is open, although opening it counts as the visit.
	since := ui.UseState(time.Time{})
	lens.Since = since.Get()
	page := notifyPage(lens)
	ui.UseEffect(func() func() {
		since.Set(page.LastVisit)
		notifyRun(func(ctx context.Context, host *apphost.Host) error {
			_, err := host.Notifications.Visit(ctx)
			return err
		})
		return nil
	}, "notif-open-once")

	counts := page.Counts
	crit, warn, info := counts.Critical, counts.Warning, counts.Info
	newCount, unread, visible := counts.New, counts.Unread, crit+warn+info
	memberID := memberFilter.Get()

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
		notifyRun(func(ctx context.Context, host *apphost.Host) error {
			_, err := host.Notifications.SetRead(ctx, true, page.Unread...)
			return err
		})
	}
	doOpenAlertSettings := func() { uistate.OpenGlobalSettingsAt("alerts") }
	doClearAll := func() {
		uistate.ConfirmModalLabeled(uistate.T("notifications.clearAllConfirm", page.Total),
			uistate.T("notifications.clearAll"), true, func(ok bool) {
				if ok {
					dismissAlerts(last, uistate.T("notifications.clearedNotice"), func(ctx context.Context, n notifications.API) (notifications.Dismissed, error) {
						return n.DismissAll(ctx)
					})
				}
			})
	}

	heroModel := notificationview.BuildHeroModel(notificationview.HeroInput{
		View:          view,
		Total:         visible,
		Counts:        notificationview.Counts(counts),
		NeedsCount:    page.NeedsYou,
		WatchingCount: page.Watching,
	})

	var heroPills []ui.Node
	if visible > 0 {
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
	if newCount > 0 {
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
	if page.InTab > 0 {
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
	members := page.Members
	if page.InTab > 0 || memberID != "" {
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
	last := useNotifyDismissed()
	pr := uistate.UsePrefs().Get()
	now := time.Now().Unix()
	lens := notifyLens()
	page := notifyPage(lens)

	undoNode := ui.CreateElement(notifUndoBar, struct{}{})

	if page.Shown == 0 {
		// When a filter (severity or member) narrowed a populated bucket to 0,
		// show a quiet callout explaining why the list is empty. When the whole
		// bucket is empty, the positive/neutral StatusHero above already carries
		// the calm all-clear message, so avoid duplicating a second empty card.
		if lens.Severity != "" || lens.MemberID != "" {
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

	buildRow := func(it notifications.Alert) ui.Node {
		timeStr := relativeTime(it.RaisedAt.Unix(), now)
		if timeStr == "" {
			timeStr = pr.FormatDate(it.RaisedAt)
		}
		if !it.Due.IsZero() {
			timeStr = notifyDueLabel(it, pr)
		}
		return ui.CreateElement(notifyRow, notifyRowProps{
			Members: page.Members,
			Item:    it,
			TimeStr: timeStr,
			OnRead: func() {
				notifyRun(func(ctx context.Context, host *apphost.Host) error {
					_, err := host.Notifications.SetRead(ctx, !it.Read, it.ID)
					return err
				})
			},
			OnDismiss: func() {
				dismissAlerts(last, uistate.T("notifications.dismissedNotice"), func(ctx context.Context, n notifications.API) (notifications.Dismissed, error) {
					return n.Dismiss(ctx, it.ID)
				})
			},
			OnSnoozeFor: func(days int) {
				notifyRun(func(ctx context.Context, host *apphost.Host) error {
					_, err := host.Notifications.Snooze(ctx, days, it.ID)
					return err
				})
			},
			OnResolve: func() { settleAlert(it) },
		})
	}

	rows := make([]ui.Node, 0, len(page.Entries))
	for _, entry := range page.Entries {
		var node ui.Node
		key := "item:" + entry.Alerts[0].ID
		if entry.RuleID == "" {
			node = buildRow(entry.Alerts[0])
		} else {
			key = "group:" + entry.RuleID
			ids := make([]string, len(entry.Alerts))
			for i, alert := range entry.Alerts {
				ids[i] = alert.ID
			}
			node = ui.CreateElement(notifGroupRow, notifGroupRowProps{
				Kind: entry.RuleID, Severity: string(entry.Alerts[0].Severity),
				Summary: notifyGroupSummary(entry.RuleID, len(entry.Alerts)), Count: len(entry.Alerts),
				Items: entry.Alerts, RenderItem: buildRow,
				OnDismissAll: func() {
					dismissAlerts(last, uistate.T("notifications.dismissedMany", len(ids)), func(ctx context.Context, n notifications.API) (notifications.Dismissed, error) {
						return n.Dismiss(ctx, ids...)
					})
				},
			})
		}
		rows = append(rows, WithKey(node, key))
	}

	feedTitle := uistate.T("notifRedesign.feedTitleNeeds")
	feedSub := uistate.T("notifRedesign.feedSubNeeds")
	if lens.Tab == notifications.Watching {
		feedTitle = uistate.T("notifRedesign.feedTitleWatching")
		feedSub = uistate.T("notifRedesign.feedSubWatching")
	}

	badgeLabel := fmt.Sprintf("%d", page.Shown)
	if page.Shown != page.InTab {
		badgeLabel = uistate.T("notifRedesign.showingCount", page.Shown, page.InTab)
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

// notifUndoBar offers to bring back what was dismissed last inside a shared ui.Callout banner.
func notifUndoBar(props struct{}) ui.Node {
	last := useNotifyDismissed()
	gone := last.Get()
	doUndo := func() {
		if notifyRun(func(ctx context.Context, host *apphost.Host) error {
			_, err := host.Notifications.Restore(ctx, *gone)
			return err
		}) {
			last.Set(nil)
			uistate.PostNotice(uistate.T("notifications.undoRestored"), false)
		}
	}
	if gone == nil {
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

// settleAlert does what an alert asks for and removes it. The area that owns the record does the
// work.
func settleAlert(alert notifications.Alert) {
	act := alert.Action
	if !notifyRun(func(ctx context.Context, host *apphost.Host) error {
		switch act.Kind {
		case notifications.PayBill:
			receipt, err := host.Recurring.MarkPaid(ctx, act.ID, act.Day)
			if err != nil {
				return err
			}
			uistate.PostKernelUndo(uistate.T("notifications.resolvedPaid"), receipt)
		case notifications.ConfirmBalance:
			receipt, err := host.Accounts.ConfirmBalances(ctx, act.ID)
			if err != nil {
				return err
			}
			uistate.PostKernelUndo(uistate.T("notifications.resolvedUpdated"), receipt)
		case notifications.CompleteTask:
			outcome, err := host.Tasks.Complete(ctx, act.ID)
			if err != nil {
				return err
			}
			uistate.PostKernelUndo(uistate.T("notifications.resolvedDone"), outcome.Receipt)
		}
		return nil
	}) {
		return
	}
	notifyRun(func(ctx context.Context, host *apphost.Host) error {
		_, err := host.Notifications.Dismiss(ctx, alert.ID)
		return err
	})
}
