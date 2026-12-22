// SPDX-License-Identifier: MIT

package loans

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// fact is one line of the details.
type fact struct{ key, text string }

// details are what is known about the loan, and what follows from it.
func (v *view) details(ctx context.Context, page rx.Getter[loans.Page], loan rx.Getter[loans.Loan]) h.Node {
	return h.Key(func(t *rx.Track) bool { return page(t).CanEdit }, func(ctx context.Context, canEdit bool) h.Node {
		o := widgets.PanelOpts{Common: kit.Common{ID: "details"}, Title: kit.Msg("web.loans.details"), HeadingLevel: 2, BodyGap: new(widgets.GapMD)}
		if canEdit {
			o.HeaderActions = []widgets.Action{{
				ID: "edit", Label: kit.Msg("web.loans.edit"), Variant: kit.Ghost,
				OnClick: func() { v.rc.SetQuery(editKey, loan(rx.Untracked()).AccountID) },
			}}
		}
		o.Body = func(ctx context.Context) h.Node {
			return h.Fragment(
				h.Key(func(t *rx.Track) string { return fmt.Sprint(facts(ctx, loan(t), page(t).Today)) }, func(ctx context.Context, _ string) h.Node {
					var items []widgets.Description
					for _, f := range facts(ctx, loan(rx.Untracked()), page(rx.Untracked()).Today) {
						items = append(items, widgets.Description{Term: kit.Msg("web.loans.fact." + f.key), Value: kit.Lit(f.text)})
					}
					return widgets.Descriptions(ctx, widgets.DescriptionsOpts{Items: items, Inline: true})
				}),
				h.If(func(t *rx.Track) bool { return loan(t).Facts.LastWhy != loans.LastSame }, func(ctx context.Context) h.Node {
					return h.P(ds.Muted, h.Text(func(t *rx.Track) string { return lastPayment(ctx, loan(t).Facts) }))
				}),
				h.If(func(t *rx.Track) bool { return loan(t).Facts.Left > 0 }, func(ctx context.Context) h.Node {
					return h.P(ds.Muted, kit.Msg("web.loans.how").Node(ctx))
				}),
			)
		}
		return widgets.Panel(ctx, o)
	})
}

// lastPayment says why the last payment is not the same as the others.
func lastPayment(ctx context.Context, f loans.Facts) string {
	return i18n.T(ctx, "web.loans.last."+string(f.LastWhy), i18n.Str("amount", design.AmountText(f.LastPayment)), i18n.Str("count", strconv.Itoa(f.Left)))
}

// facts are the details somebody entered or that follow from them. What nobody said is left out.
func facts(ctx context.Context, l loans.Loan, today time.Time) []fact {
	var out []fact
	add := func(known bool, key string, text func() string) {
		if known {
			out = append(out, fact{key, text()})
		}
	}
	f := l.Facts
	add(l.Owed != nil, "owed", func() string { return design.AmountText(*l.Owed) })
	add(true, "confirmed", func() string {
		if l.Checked.IsZero() {
			return i18n.T(ctx, "web.loans.fact.never")
		}
		return design.Day(ctx, l.Checked, today)
	})
	add(f.Rate != nil, "rate", func() string { return design.RateText(*f.Rate) })
	add(f.Payment != nil, "payment", func() string {
		if amount := design.AmountText(*f.Payment); !f.WorkedOut {
			return amount
		}
		return i18n.T(ctx, "web.loans.fact.worked", i18n.Str("amount", design.AmountText(*f.Payment)))
	})
	add(f.Includes != nil, "includes", func() string { return design.AmountText(*f.Includes) })
	add(f.DueDay != 0, "day", func() string { return strconv.Itoa(f.DueDay) })
	add(f.Left > 0, "count", func() string { return strconv.Itoa(f.Left) })
	add(f.Left > 0, "last", func() string { return design.AmountText(f.LastPayment) })
	add(f.Left > 0, "total", func() string { return design.AmountText(f.Total) })
	add(!f.First.IsZero(), "first", func() string { return design.Month(f.First) })
	add(!f.TermEnds.IsZero(), "term", func() string { return design.Month(f.TermEnds) })
	add(true, "kind", func() string { return i18n.T(ctx, "web.loans.kind."+string(f.Type)) })
	add(f.Lender != "", "lender", func() string { return f.Lender })
	return out
}
