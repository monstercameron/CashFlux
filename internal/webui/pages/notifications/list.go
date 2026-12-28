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

// atFirst is how many rows a group shows until the person asks for the others. Sixty urgent ones must
// not hide that there is more below them.
const atFirst = 6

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

// entries are the rows of the kernel, which puts several of a kind in one unless they are urgent.
func entries(severity notifications.Severity, in notifications.Page) []entry {
	out := make([]entry, len(in.Entries))
	for i, e := range in.Entries {
		out[i] = one(e.Alerts[0])
		if len(e.Alerts) > 1 {
			// A rule may have several alerts in more than one group.
			out[i] = entry{id: string(severity) + "." + e.RuleID, alerts: e.Alerts}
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

func (p part) ids() []string {
	var out []string
	for _, e := range p.entries {
		out = append(out, e.ids()...)
	}
	return out
}

func (b board) ids() []string {
	var out []string
	for _, p := range b.parts() {
		out = append(out, p.ids()...)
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

// alerts is the list of what is going on now, or a line that there is nothing.
func (p *page) alerts(ctx context.Context) h.Node {
	return design.Load(ctx, design.LoadOpts[board]{Data: p.data, Lines: 6, View: func(_ context.Context, now rx.Getter[board]) h.Node {
		return h.IfElse(func(t *rx.Track) bool { return len(now(t).ids()) > 0 }, func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{
				Label: kit.Msg("web.notifications.title"), Limit: atFirst,
				Groups: func(t *rx.Track) []design.Group { return p.groups(ctx, now(t)) },
			})
		}, func(context.Context) h.Node {
			who := func(t *rx.Track) string { return now(t).memberName(p.rc.Query(t, design.MemberKey)) }
			return h.Key(who, nobody)
		})
	}})
}

// nobody is shown when there are no alerts, or none for the member with this name.
func nobody(ctx context.Context, name string) h.Node {
	o := widgets.EmptyOpts{Title: kit.Msg("web.notifications.empty.title"), Text: kit.Msg("web.notifications.empty.text"), HeadingLevel: 2}
	if name != "" {
		o.Title, o.Text = kit.Lit(i18n.T(ctx, "web.notifications.empty.member", i18n.Str("name", name))), kit.Text{}
		o.Actions = []widgets.Action{{ID: "everyone", Label: kit.Msg("web.notifications.empty.everyone"), Variant: kit.Secondary, Href: "/notifications"}}
	}
	return design.EmptyState(ctx, o)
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
		if part.severity == notifications.Info && part.alerts > 1 {
			group.Action = &widgets.Action{ID: "all", Label: kit.Msg("web.notifications.all"), Variant: kit.Ghost, OnClick: func() { p.dismiss(part.ids(), nothing) }}
		}
		out = append(out, group)
	}
	return out
}

func (p *page) row(ctx context.Context, b board, e entry) design.Row {
	first := e.alerts[0]
	out := design.Row{ID: e.id, Href: openAddress(e.id), Title: design.Kept(ctx, first.Title), Detail: design.Kept(ctx, first.Body), Menu: p.menu(ctx, e)}
	if len(e.alerts) > 1 {
		out.Title, out.Detail = several(ctx, e), ""
		show := kit.Msg("web.notifications.do.show")
		out.Actions = []widgets.Action{{ID: "show", Label: show, Variant: kit.Secondary, Href: out.Href}}
		out.ActionLabels = []kit.Text{kit.Msg("web.notifications.do.of", i18n.Str("action", show.Resolve(ctx)), i18n.Str("title", out.Title))}
		return out
	}
	if name := b.memberName(first.MemberID); name != "" && len(b.urgent.Members) > 1 {
		out.Facts = []design.Fact{{Text: i18n.T(ctx, "web.notifications.fact.for", i18n.Str("name", name))}}
	}
	if done, ok := p.doneButton(first, nothing); ok {
		out.Actions = append(out.Actions, done)
		out.ActionLabels = append(out.ActionLabels, kit.Msg("web.notifications.do.of", i18n.Str("action", done.Label.Resolve(ctx)), i18n.Str("title", out.Title)))
	}
	if settle, ok := p.button(first); ok {
		if len(out.Actions) > 0 {
			settle.Variant = kit.Ghost
		}
		out.Actions = append(out.Actions, settle)
		out.ActionLabels = append(out.ActionLabels, kit.Msg("web.notifications.do.of", i18n.Str("action", settle.Label.Resolve(ctx)), i18n.Str("title", out.Title)))
	}
	return out
}

// several is the title of a row for more than one alert.
func several(ctx context.Context, e entry) string {
	return i18n.Plural(ctx, "web.notifications.many."+words[e.alerts[0].Kind], float64(len(e.alerts)), design.Count("count", len(e.alerts)))
}

func levelText(severity notifications.Severity) string {
	return "web.notifications.level." + string(severity)
}
