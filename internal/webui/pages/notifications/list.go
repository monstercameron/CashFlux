// SPDX-License-Identifier: MIT

package notifications

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// part is one group of the list.
type part struct {
	severity notifications.Severity
	alerts   int
	entries  []entry
}

// entry is one row, for one alert or for several of a kind. Its id is what opens its drawer.
type entry struct {
	id     string
	alerts []notifications.Alert
}

func one(alert notifications.Alert) entry {
	return entry{id: alert.ID, alerts: []notifications.Alert{alert}}
}

func (b board) parts() []part {
	return []part{
		{notifications.Critical, b.urgent.Shown, entries(notifications.Critical, b.urgent)},
		{notifications.Warning, b.look.Shown, entries(notifications.Warning, b.look)},
		{notifications.Info, b.info.Shown, entries(notifications.Info, b.info)},
	}
}

// entries are the rows of the kernel. Urgent alerts always stand on their own, because each needs
// something done.
func entries(severity notifications.Severity, in notifications.Page) []entry {
	var out []entry
	for _, e := range in.Entries {
		if len(e.Alerts) > 1 && severity != notifications.Critical {
			// A rule may have several alerts in both of the other groups.
			out = append(out, entry{id: string(severity) + "." + e.RuleID, alerts: e.Alerts})
			continue
		}
		for _, alert := range e.Alerts {
			out = append(out, one(alert))
		}
	}
	return out
}

func (e entry) ids() []string {
	out := make([]string, len(e.alerts))
	for i, alert := range e.alerts {
		out[i] = alert.ID
	}
	return out
}

func (b board) ids() []string {
	var out []string
	for _, p := range b.parts() {
		for _, e := range p.entries {
			out = append(out, e.ids()...)
		}
	}
	return out
}

// find returns what the drawer shows: a row of the list, or one alert out of several of a kind.
func (b board) find(id string) (entry, bool) {
	for _, p := range b.parts() {
		for _, e := range p.entries {
			if e.id == id {
				return e, true
			}
			for _, alert := range e.alerts {
				if alert.ID == id {
					return one(alert), true
				}
			}
		}
	}
	return entry{}, false
}

func (b board) memberName(id string) string {
	for _, m := range b.urgent.Members {
		if m.ID == id {
			return m.Name
		}
	}
	return ""
}

// alerts is the list of what is going on now.
func (p *page) alerts(ctx context.Context) h.Node {
	return design.Load(ctx, design.LoadOpts[board]{
		Data: p.data, Lines: 6,
		Empty: func(b board) bool { return len(b.ids()) == 0 },
		EmptyView: &widgets.EmptyOpts{
			Title: kit.Msg("web.notifications.empty.title"), Text: kit.Msg("web.notifications.empty.text"), HeadingLevel: 2,
		},
		View: func(ctx context.Context, now rx.Getter[board]) h.Node {
			return design.Rows(ctx, design.RowsOpts{
				Label:  kit.Msg("web.notifications.title"),
				Groups: func(t *rx.Track) []design.Group { return p.groups(ctx, now(t)) },
			})
		},
	})
}

func (p *page) groups(ctx context.Context, b board) []design.Group {
	var out []design.Group
	for _, part := range b.parts() {
		if len(part.entries) == 0 {
			continue
		}
		group := design.Group{ID: string(part.severity), Title: i18n.T(ctx, levelText(part.severity)), Count: part.alerts}
		for _, e := range part.entries {
			group.Rows = append(group.Rows, p.row(ctx, b, e))
		}
		out = append(out, group)
	}
	return out
}

func (p *page) row(ctx context.Context, b board, e entry) design.Row {
	first := e.alerts[0]
	out := design.Row{ID: e.id, Href: openAddress(e.id), Title: say(ctx, first.Title), Detail: say(ctx, first.Body), Menu: p.menu(ctx, e)}
	if len(e.alerts) > 1 {
		out.Title, out.Detail = several(ctx, e), ""
		out.Actions = []widgets.Action{{ID: "show", Label: kit.Msg("web.notifications.do.show"), Variant: kit.Secondary, Href: out.Href}}
		return out
	}
	if name := b.memberName(first.MemberID); name != "" {
		out.Facts = []design.Fact{{Text: i18n.T(ctx, "web.notifications.fact.for", i18n.Str("name", name))}}
	}
	if settle, ok := button(first); ok {
		out.Actions = []widgets.Action{settle}
	}
	return out
}

// several is the title of a row for more than one alert.
func several(ctx context.Context, e entry) string {
	return i18n.Plural(ctx, "web.notifications.many."+kindOf(e.alerts[0]), float64(len(e.alerts)), i18n.Int("count", len(e.alerts)))
}

func levelText(severity notifications.Severity) string {
	return "web.notifications.level." + string(severity)
}
