// SPDX-License-Identifier: MIT

package networth

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// changes lists what led from the first figure to the present one, by reason or by account.
func (w *worth) changes(ctx context.Context, page rx.Getter[networth.Page]) h.Node {
	accounts := w.is(groupKey, byAccount)
	return widgets.Panel(ctx, widgets.PanelOpts{
		Common: kit.Common{ID: "changes"}, Title: kit.Msg("web.networth.changed"), HeadingLevel: 2,
		Body: func(ctx context.Context) h.Node {
			return h.Fragment(
				says(func(t *rx.Track) []design.Sentence { return changed(ctx, page(t), accounts(t)) }),
				h.If(func(t *rx.Track) bool { p := page(t); return len(p.Steps)+len(p.Movers) > 0 }, func(ctx context.Context) h.Node {
					return h.Fragment(
						w.segmented(ctx, groupKey, "web.networth.group", "reason", byAccount),
						shortList(ctx, kit.Msg("web.networth.changed"), func(t *rx.Track) []design.Row {
							if accounts(t) {
								return moverRows(ctx, page(t))
							}
							return stepRows(ctx, page(t))
						}))
				}))
		},
	})
}

// changed is the sentence over the list.
func changed(ctx context.Context, p networth.Page, byAccount bool) []design.Sentence {
	switch {
	case len(p.Steps)+len(p.Movers) > 0:
		out := []design.Sentence{design.Say("web.networth.changed.range",
			design.Figure("before", design.AmountText(p.Start), design.Plain), design.Figure("now", design.AmountText(p.Net.Amount), design.Plain))}
		if len(p.Steps) == 0 && !byAccount {
			out = append(out, design.Say("web.networth.changed.evenedOut"))
		}
		return out
	case p.Answer.Way == networth.Started:
		return []design.Sentence{design.Say("web.networth.changed.started")}
	}
	return []design.Sentence{design.Say("web.networth.changed.none", design.Word("day", opened(ctx, p)))}
}

func stepRows(ctx context.Context, p networth.Page) []design.Row {
	rows := make([]design.Row, len(p.Steps))
	for i, step := range p.Steps {
		rows[i] = changeRow(string(step.Kind), i18n.T(ctx, stepKey(step.Kind, step.Amount)), step.Amount)
	}
	return rows
}

func moverRows(ctx context.Context, p networth.Page) []design.Row {
	rows := make([]design.Row, len(p.Movers))
	for i, account := range p.Movers {
		rows[i] = changeRow(account.ID, account.Name, account.Move)
		rows[i].Href = transactions(p.Window, account.ID)
		rows[i].Detail = i18n.T(ctx, "web.networth.changed.moved", i18n.Str("before", design.AmountText(account.Start)), i18n.Str("now", design.AmountText(account.End)))
	}
	return rows
}

// changeRow is a part of the change, with its sign. Going down is not an error, so it stays in ink.
func changeRow(id, title string, amount money.Money) design.Row {
	row := design.Row{ID: id, Title: title, Total: &kernel.Total{Amount: amount}, Signed: true}
	if amount.IsPositive() {
		row.Tone = design.Good
	}
	return row
}

// stepKey is the name of a reason. Those that can go both ways have a name for each.
func stepKey(kind networth.StepKind, amount money.Money) string {
	key := "web.networth.step." + string(kind)
	if amount.IsNegative() && (kind == networth.Kept || kind == networth.Market) {
		key += ".down"
	}
	return key
}
