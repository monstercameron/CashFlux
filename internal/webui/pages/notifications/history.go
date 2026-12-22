// SPDX-License-Identifier: MIT

package notifications

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

const (
	historyAddress = "/notifications?" + viewKey + "=" + viewHistory

	searchKey = "q"
	levelKey  = "level"
	// atOnce is how many past alerts show, and how many more each time.
	atOnce = 20
	// typingPause is how long to wait before searching for what was typed.
	typingPause = 250 * time.Millisecond
)

// history lists past alerts, newest first, with a search.
func (p *page) history(ctx context.Context) h.Node {
	data := design.ReadBy(ctx, func(t *rx.Track) notifications.Search {
		return notifications.Search{Text: p.rc.Query(t, searchKey), Severity: notifications.Severity(p.rc.Query(t, levelKey))}
	}, p.area.History)
	return design.Load(ctx, design.LoadOpts[notifications.History]{
		Data: data, Lines: 6,
		Empty:     func(found notifications.History) bool { return found.Total == 0 },
		EmptyView: &widgets.EmptyOpts{Title: kit.Msg("web.notifications.history.empty"), HeadingLevel: 2},
		View: func(ctx context.Context, found rx.Getter[notifications.History]) h.Node {
			return h.Fragment(p.finder(ctx), h.IfElse(
				func(t *rx.Track) bool { return len(found(t).Alerts) > 0 },
				func(ctx context.Context) h.Node { return past(ctx, found) },
				func(ctx context.Context) h.Node {
					return widgets.EmptyState(ctx, widgets.EmptyOpts{
						Compact: true, HeadingLevel: 2, Title: kit.Msg("web.notifications.none.title"),
						Actions: []widgets.Action{{ID: "clear", Label: kit.Msg("web.notifications.none.clear"), Variant: kit.Secondary, Href: historyAddress}},
					})
				}))
		},
	})
}

// finder narrows the history by words and by how much the alerts mattered. It adds no steps to the
// way back.
func (p *page) finder(ctx context.Context) h.Node {
	put := func(key, value string) { p.rc.SetQuery(key, value, router.WithReplace()) }
	words, level := rx.New(""), rx.New("")
	rx.WatchSync(ctx, func(t *rx.Track) { words.Set(p.rc.Query(t, searchKey)) })
	rx.WatchSync(ctx, func(t *rx.Track) { level.Set(p.rc.Query(t, levelKey)) })
	levels := []kit.Option{{Value: "", Label: kit.Msg("web.notifications.level.any")}}
	for _, severity := range []notifications.Severity{notifications.Critical, notifications.Warning, notifications.Info} {
		levels = append(levels, kit.Option{Value: string(severity), Label: kit.Msg(levelText(severity))})
	}
	return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, FillNarrow: true, Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return kit.SearchField(ctx, kit.SearchFieldOpts{
				Label: kit.Msg("web.notifications.search"), Value: words, Clearable: true, Debounce: typingPause,
				OnSearch: func(text string) { put(searchKey, text) },
			})
		},
		func(ctx context.Context) h.Node {
			return kit.Select(ctx, kit.SelectOpts{
				Label: kit.Msg("web.notifications.level"), Value: level, Options: levels, OnChange: func(chosen string) { put(levelKey, chosen) },
			})
		},
	}})
}

func past(ctx context.Context, found rx.Getter[notifications.History]) h.Node {
	limit := rx.New(atOnce)
	return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.notifications.past"), Groups: func(t *rx.Track) []design.Group {
		alerts := found(t).Alerts
		group := design.Group{ID: viewHistory, Title: i18n.T(ctx, "web.notifications.past"), Count: len(alerts)}
		if shown := limit.Get(t); len(alerts) > shown {
			alerts = alerts[:shown]
			group.More = &widgets.Action{ID: "more", Label: kit.Msg("web.notifications.more"), Variant: kit.Ghost, OnClick: func() { limit.Set(shown + atOnce) }}
		}
		for _, alert := range alerts {
			group.Rows = append(group.Rows, design.Row{ID: alert.ID, Title: say(ctx, alert.Title), Facts: []design.Fact{
				{Text: i18n.T(ctx, "web.notifications.fact.noticed", i18n.Str("day", dayOf(ctx, alert.RaisedAt)))},
				{Text: i18n.T(ctx, levelText(alert.Severity)), Tone: tones[alert.Severity]},
			}})
		}
		return []design.Group{group}
	}})
}

var tones = map[notifications.Severity]design.Tone{notifications.Critical: design.Bad, notifications.Warning: design.Watch}
