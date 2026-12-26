// SPDX-License-Identifier: MIT

package assistant

import (
	"context"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// why shows the figures behind an answer, and what left the device for it.
func (p *page) why(ctx context.Context, id string) h.Node {
	data := design.Read(ctx, func(ctx context.Context) (found[assistant.Explanation], error) {
		return orGone(p.area.Explain(ctx, id))
	})
	return loadFound(ctx, data, p.closePanel, func(ctx context.Context, now rx.Getter[assistant.Explanation]) h.Node {
		return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapLG, Items: []func(context.Context) h.Node{
			func(ctx context.Context) h.Node {
				return h.P(ds.Prose, h.Text(func(t *rx.Track) string {
					v := now(t)
					if v.Sent == nil {
						return i18n.T(ctx, "web.assistant.why.nothing")
					}
					return i18n.T(ctx, "web.assistant.why.to", i18n.Str("service", v.Sent.Service), i18n.Str("moment", design.Moment(ctx, v.Sent.At, v.Today)))
				}))
			},
			func(ctx context.Context) h.Node {
				return h.If(func(t *rx.Track) bool { return now(t).Sent != nil }, func(ctx context.Context) h.Node { return sent(ctx, now) })
			},
			func(ctx context.Context) h.Node {
				return h.If(func(t *rx.Track) bool { return len(now(t).Figures) > 0 }, func(ctx context.Context) h.Node { return figures(ctx, now) })
			},
		}})
	})
}

// figures are what the answer was made from, each with a link to the page that shows it.
func figures(ctx context.Context, now rx.Getter[assistant.Explanation]) h.Node {
	return design.Rows(ctx, design.RowsOpts{Plain: true, Label: kit.Msg("web.assistant.why.figures"), Title: kit.Msg("web.assistant.why.figures"), Rows: func(t *rx.Track) []design.Row {
		v := now(t)
		out := make([]design.Row, len(v.Figures))
		for i, figure := range v.Figures {
			out[i] = design.Row{ID: strconv.Itoa(i), Title: said(ctx, figure.Says, v.Today), Href: figureHref(figure), Total: &v.Figures[i].Total}
			if !figure.From.IsZero() && figure.Says.Kind != assistant.FigurePayment { // its name has the day
				if figure.From.Equal(figure.To) {
					out[i].Detail = design.Day(ctx, figure.From, v.Today)
				} else {
					out[i].Detail = i18n.T(ctx, "web.assistant.days", i18n.Str("from", design.DayAlone(ctx, figure.From, v.Today)), i18n.Str("to", design.DayAlone(ctx, figure.To, v.Today)))
				}
			}
		}
		return out
	}})
}

// sent lists what the service got, and what it cost.
func sent(ctx context.Context, now rx.Getter[assistant.Explanation]) h.Node {
	of := func(t *rx.Track) assistant.Sent {
		if v := now(t).Sent; v != nil {
			return *v
		}
		return assistant.Sent{}
	}
	return widgets.Descriptions(ctx, widgets.DescriptionsOpts{Items: []widgets.Description{
		{Term: kit.Msg("web.assistant.why.sent"), Content: func(ctx context.Context) h.Node {
			return lines(func(t *rx.Track) []string { return itemTexts(ctx, of(t).Items) })
		}},
		{Term: kit.Msg("web.assistant.why.cost"), Content: func(ctx context.Context) h.Node {
			return h.Text(func(t *rx.Track) string { return costText(ctx, of(t).Cost) })
		}},
	}})
}
