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
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/router"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

const notifHistoryPreviewLimit = 15

// notifHistoryProps carries the app handle into the archive view.
type notifHistoryProps struct{ App *appstate.App }

// notifHistoryRowProps are the props for one archived-notification row. The row
// is its own component so its optional navigation On* hook sits at a stable
// render depth.
type notifHistoryRowProps struct {
	Rec     notifications.Past
	TimeStr string
}

// notifHistoryRow renders one archived notification: a tokenized severity dot,
// the message, and a "severity · time" metadata row.
func notifHistoryRow(props notifHistoryRowProps) ui.Node {
	rec := props.Rec
	sev, title := string(rec.Severity), uistate.ResolveText(rec.Title)

	route := rec.Link
	nav := router.UseNavigate()
	goResource := ui.UseEvent(Prevent(func() {
		if route != "" {
			nav.Navigate(uistate.RoutePath(route))
		}
	}))

	rowCls := "nhx-row"
	if rec.Read {
		rowCls += " is-read"
	} else {
		rowCls += " is-unread"
	}

	rowArgs := []any{ClassStr(rowCls), Attr("role", "listitem"), Attr("data-testid", "notif-history-row-"+rec.ID)}
	if route != "" {
		rowArgs = append(rowArgs,
			Attr("role", "button"), Attr("tabindex", "0"),
			Attr("aria-label", uistate.T("notifications.openResource", title)),
			OnClick(goResource))
	}
	rowArgs = append(rowArgs,
		Span(ClassStr("nhx-dot "+notifySeverityClass(sev)), Attr("aria-hidden", "true")),
		Div(css.Class("nhx-body"),
			Div(css.Class("nhx-msg"), title),
			Div(css.Class("nhx-foot"),
				Span(ClassStr("nhx-sev-tag "+notifySeverityClass(sev)), notifySeverityLabel(sev)),
				Span(css.Class("nhx-sep"), "·"),
				Span(css.Class("nhx-time"), props.TimeStr),
			),
		),
	)
	return Div(rowArgs...)
}

// notificationHistoryView is the redesigned persisted archive tab: a compact
// StatusHero with Clear history action, followed by a ui.Card holding the
// search/severity filter bar and an expandable list of archived alerts.
func notificationHistoryView(props notifHistoryProps) ui.Node {
	_ = props
	_ = uistate.UseDataRevision().Get()

	search := ui.UseState("")
	sev := ui.UseState("")
	pr := uistate.UsePrefs().Get()

	onSearch := ui.UseEvent(func(v string) { search.Set(v) })
	onSev := ui.UseEvent(func(e ui.Event) { sev.Set(e.GetValue()) })
	doClearHistory := func() {
		notifyRun(func(ctx context.Context, host *apphost.Host) error {
			receipt, err := host.Notifications.ClearHistory(ctx)
			if err == nil {
				uistate.PostKernelUndo(uistate.T("notifHistory.cleared"), receipt)
			}
			return err
		})
	}

	q := search.Get()
	s := sev.Get()
	history := notifyQuery(func(ctx context.Context, n notifications.API) (notifications.History, error) {
		return n.History(ctx, notifications.Search{Text: q, Severity: notifications.Severity(s)})
	})
	items, total := history.Alerts, history.Total

	heroTone := uiw.StatusHeroNeutral
	heroBadge := uiw.Pill(uiw.PillProps{
		Label: uistate.T("notifRedesign.historyBadgeEmpty"),
		Tone:  uiw.PillNeutral,
	})
	if total > 0 {
		heroTone = uiw.StatusHeroAccent
		heroBadge = uiw.Pill(uiw.PillProps{
			Label: uistate.T("notifHistory.count", total),
			Tone:  uiw.PillAccent,
		})
	}

	hero := uiw.StatusHero(uiw.StatusHeroProps{
		Tone:     heroTone,
		Title:    uistate.T("notifRedesign.historyHeroTitle"),
		Subtitle: uistate.T("notifRedesign.historyHeroSub"),
		Pills:    []ui.Node{heroBadge},
		Action: uiw.ActionButton(uiw.ActionButtonProps{
			Label:     uistate.T("notifHistory.clear"),
			AriaLabel: uistate.T("notifHistory.clearAria"),
			TestID:    "notif-history-clear",
			Kind:      uiw.ActionDanger,
			Class:     "btn-sm",
			Disabled:  total == 0,
			OnClick:   doClearHistory,
		}),
		TestID: "notif-history-hero",
	})

	bar := Div(css.Class("nhx-bar"),
		Input(css.Class("nhx-search"), Type("search"), Attr("data-testid", "notif-history-search"),
			Placeholder(uistate.T("notifHistory.searchPlaceholder")),
			Attr("aria-label", uistate.T("notifHistory.searchAria")),
			OnInput(onSearch), uiw.FieldValue(q)),
		Select(css.Class("nhx-select"), Attr("data-testid", "notif-history-filter"),
			Attr("aria-label", uistate.T("notifications.showLabel")), OnChange(onSev),
			Option(Value(""), SelectedIf(s == ""), uistate.T("notifHistory.filterAll")),
			Option(Value("critical"), SelectedIf(s == "critical"), notifySeverityLabel("critical")),
			Option(Value("warning"), SelectedIf(s == "warning"), notifySeverityLabel("warning")),
			Option(Value("info"), SelectedIf(s == "info"), notifySeverityLabel("info")),
		),
	)

	var listBody ui.Node
	if len(items) == 0 {
		title := uistate.T("notifHistory.empty")
		var body ui.Node = Text(uistate.T("notifHistory.emptyHint"))
		if q != "" || s != "" {
			title = uistate.T("notifHistory.noMatch")
			body = nil
		}
		listBody = uiw.Callout(uiw.CalloutProps{
			Tone:   uiw.CalloutInfo,
			Title:  title,
			Body:   body,
			TestID: "notif-history-empty",
		})
	} else {
		now := time.Now().Unix()
		rows := make([]ui.Node, 0, len(items))
		for _, rec := range items {
			timeStr := relativeTime(rec.RaisedAt.Unix(), now)
			if timeStr == "" {
				timeStr = pr.FormatDate(rec.RaisedAt)
			}
			rows = append(rows, WithKey(
				ui.CreateElement(notifHistoryRow, notifHistoryRowProps{Rec: rec, TimeStr: timeStr}),
				rec.ID,
			))
		}
		listBody = uiw.ExpandableList(uiw.ExpandableListProps{
			Items:         rows,
			Limit:         notifHistoryPreviewLimit,
			ShowMoreLabel: notifShowMore,
			ShowLessLabel: uistate.T("notifRedesign.showLess"),
			ListClass:     "nhx-list",
			TestID:        "notif-history-more",
		})
	}

	badgeLabel := fmt.Sprintf("%d", len(items))
	if len(items) != total {
		badgeLabel = uistate.T("notifRedesign.showingCount", len(items), total)
	}

	archiveCard := uiw.Card(uiw.CardProps{
		Header: uiw.SectionHeader(uiw.SectionHeaderProps{
			Title:        uistate.T("notifRedesign.historyArchiveTitle"),
			Subtitle:     uistate.T("notifRedesign.historyArchiveSub"),
			HeadingLevel: 3,
			Badge:        uiw.Pill(uiw.PillProps{Label: badgeLabel, Tone: uiw.PillNeutral}),
		}),
		Body: Div(css.Class("cf-stack"),
			bar,
			listBody,
		),
	})

	return Div(css.Class("cf-stack"), Attr("data-testid", "notif-history-surface"),
		hero,
		archiveCard,
	)
}

// notifShowMore labels the collapsed toggle on the notification lists.
func notifShowMore(hidden int) string { return uistate.T("notifRedesign.showMore", hidden) }
