// SPDX-License-Identifier: MIT

package networth

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// milestones lists what happened in the whole history, whatever time is shown. Few people need it,
// so it starts closed.
func milestones(ctx context.Context, page rx.Getter[networth.Page]) h.Node {
	return widgets.Panel(ctx, widgets.PanelOpts{
		Common: kit.Common{ID: "milestones"}, Title: kit.Msg("web.networth.mile"), HeadingLevel: 2, Collapsible: true, Open: rx.New(false),
		Body: func(ctx context.Context) h.Node {
			return h.Fragment(
				h.If(func(t *rx.Track) bool { return len(page(t).Milestones) == 0 }, func(ctx context.Context) h.Node {
					return h.P(ds.Muted, kit.Msg("web.networth.mile.none").Node(ctx))
				}),
				shortList(ctx, kit.Msg("web.networth.mile"), func(t *rx.Track) []design.Row { return milestoneRows(ctx, page(t).Milestones) }),
				h.If(func(t *rx.Track) bool { return page(t).Next != nil }, func(ctx context.Context) h.Node {
					return h.P(ds.Muted, h.Text(func(t *rx.Track) string { return ahead(ctx, page(t).Next) }))
				}),
				h.If(func(t *rx.Track) bool { return pace(ctx, page(t)) != "" }, func(ctx context.Context) h.Node {
					return h.P(ds.Muted, h.Text(func(t *rx.Track) string { return pace(ctx, page(t)) }))
				}),
			)
		},
	})
}

func milestoneRows(ctx context.Context, list []networth.Milestone) []design.Row {
	rows := make([]design.Row, len(list))
	for i, m := range list {
		amount, before := i18n.Str("amount", design.AmountText(m.Amount)), i18n.Str("before", design.AmountText(m.From))
		rows[i] = design.Row{
			ID:    string(m.Kind) + " " + m.Day.Format(time.DateOnly) + " " + design.AmountText(m.Amount),
			Title: i18n.T(ctx, "web.networth.mile."+string(m.Kind), amount, before), Detail: design.Month(m.Day),
		}
		if m.Months > 0 {
			rows[i].Detail = plural(ctx, "web.networth.mile.after", m.Months, i18n.Str("month", design.Month(m.Day)), before)
		}
	}
	return rows
}

// pace says what the estimate of the next round figure rests on, or why there is none.
func pace(ctx context.Context, p networth.Page) string {
	switch {
	case p.Next != nil:
		return plural(ctx, "web.networth.mile.pace", p.Next.Average, i18n.Str("amount", design.AmountText(p.Next.PerMonth)))
	case p.Stalled:
		return i18n.T(ctx, "web.networth.mile.stalled")
	}
	return ""
}

// ahead says when the next round figure would be reached.
func ahead(ctx context.Context, next *networth.Next) string {
	if next == nil {
		return ""
	}
	return plural(ctx, "web.networth.next", next.Months, i18n.Str("amount", design.AmountText(next.Amount)))
}
