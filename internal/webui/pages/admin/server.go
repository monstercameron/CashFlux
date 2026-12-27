// SPDX-License-Identifier: MIT

package admin

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/admin"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// server is what the server holds and, when it takes payments, its subscriptions,
// in one or two columns.
func server(ctx context.Context, overview rx.Getter[admin.Overview], columns int) h.Node {
	billing := func(t *rx.Track) *admin.Billing { return overview(t).Billing }
	return widgets.Grid(ctx, widgets.GridOpts{Columns: columns, Gap: widgets.GapLG, Items: []widgets.GridItem{
		{Body: func(ctx context.Context) h.Node {
			return figures(ctx, "web.admin.server", func(ctx context.Context, t *rx.Track) []widgets.Description { return held(ctx, overview(t)) })
		}},
		{Body: func(ctx context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return billing(t) != nil }, func(ctx context.Context) h.Node { return subscriptions(ctx, billing) })
		}},
	}})
}

// figures is a panel with one figure per line.
func figures(ctx context.Context, title string, lines func(context.Context, *rx.Track) []widgets.Description, after ...h.Item) h.Node {
	return design.Panel(ctx, widgets.PanelOpts{Title: kit.Msg(title), HeadingLevel: 2, Body: func(ctx context.Context) h.Node {
		return h.Fragment(append([]h.Item{h.Key(func(t *rx.Track) string {
			shown := ""
			for _, line := range lines(ctx, t) {
				shown += line.Term.Resolve(ctx) + " " + line.Value.Resolve(ctx) + "\n"
			}
			return shown
		}, func(ctx context.Context, _ string) h.Node {
			return widgets.Descriptions(ctx, widgets.DescriptionsOpts{Inline: true, Items: lines(ctx, rx.Untracked())})
		})}, after...)...)
	}})
}

func line(key, value string) widgets.Description {
	return widgets.Description{Term: kit.Msg(key), Value: kit.Lit(value)}
}

func held(ctx context.Context, now admin.Overview) []widgets.Description {
	var lines []widgets.Description
	if now.Files != nil {
		lines = append(lines, line("web.admin.server.files", design.Bytes(ctx, *now.Files)))
	}
	if now.AI != nil {
		lines = append(lines, line("web.admin.server.requests", design.Decimal(now.AI.Requests, 0)), line("web.admin.server.tokens", design.Decimal(now.AI.Tokens, 0)))
	}
	return append(lines, line("web.admin.server.checked", design.Moment(ctx, now.Checked, now.Today)))
}

func subscriptions(ctx context.Context, billing rx.Getter[*admin.Billing]) h.Node {
	return figures(ctx, "web.admin.subs", func(ctx context.Context, t *rx.Track) []widgets.Description {
		now := billing(t)
		if now == nil {
			return nil
		}
		count := func(key string, n int) widgets.Description { return line(key, design.Decimal(int64(n), 0)) }
		lines := []widgets.Description{
			count("web.admin.subs.active", now.Active), count("web.admin.subs.trial", now.Trial),
			count("web.admin.subs.late", now.Late), count("web.admin.subs.canceled", now.Canceled),
		}
		if now.Income != nil {
			lines = append(lines, line("web.admin.subs.income", design.AmountText(*now.Income)))
		}
		return lines
	}, h.Key(func(t *rx.Track) string { return incomeNote(ctx, billing(t)) }, func(_ context.Context, note string) h.Node {
		if note == "" {
			return h.Fragment()
		}
		return h.P(ds.Prose, h.T(note))
	}))
}

// incomeNote says what the income is made of and what it leaves out.
func incomeNote(ctx context.Context, now *admin.Billing) string {
	if now == nil || now.Income == nil {
		return ""
	}
	note := i18n.T(ctx, "web.admin.subs.incomeNote")
	if now.Unpriced > 0 {
		note += " " + i18n.Plural(ctx, "web.admin.subs.unpriced", float64(now.Unpriced), design.Count("count", now.Unpriced))
	}
	return note
}
