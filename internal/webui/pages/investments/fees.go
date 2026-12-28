// SPDX-License-Identifier: MIT

package investments

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// fees says what the funds take each year without sending a bill.
func (p *page) fees(ctx context.Context, data rx.Getter[sheet]) h.Node {
	fees := func(t *rx.Track) investments.Fees { return data(t).Fees }
	title := kit.Msg("web.investments.fees")
	return design.Panel(ctx, widgets.PanelOpts{
		Common: kit.Common{ID: "fees"}, Title: title, HeadingLevel: 2,
		Body: func(ctx context.Context) h.Node {
			return h.Fragment(
				says(ctx, func(t *rx.Track) []design.Sentence { return costs(ctx, fees(t)) }),
				h.If(func(t *rx.Track) bool { return len(fees(t).Rows) > 0 }, func(ctx context.Context) h.Node {
					return design.Rows(ctx, design.RowsOpts{Label: title, Plain: true, Limit: atFirst, Rows: func(t *rx.Track) []design.Row {
						rows := make([]design.Row, len(fees(t).Rows))
						for i, fee := range fees(t).Rows {
							rows[i] = design.Row{
								ID: fee.HoldingID, Title: fee.Name, Href: openAddress(fee.HoldingID), Total: total(fee.Yearly),
								Detail: i18n.T(ctx, "web.investments.fees.rate", i18n.Str("percent", decimal(fee.Percent, 0))),
							}
						}
						return rows
					}})
				}),
				h.Key(func(t *rx.Track) investments.Fee { return firstFee(data(t).Page) }, func(ctx context.Context, first investments.Fee) h.Node {
					if first.HoldingID == "" {
						return h.Fragment()
					}
					return design.Button(ctx, kit.ButtonOpts{
						Common: kit.Common{ID: "enter-fee", Size: kit.SizeSm}, Label: kit.Msg("web.investments.fees.enter", i18n.Str("name", first.Name)), Variant: kit.Secondary,
						OnClick: func() { p.open(panel{verb: editKey, id: first.HoldingID}) },
					})
				}),
				feeless(ctx, data),
			)
		},
	})
}

// firstFee is the holding to begin with while no fee is known.
func firstFee(p investments.Page) investments.Fee {
	if !p.CanEdit || len(p.Fees.Rows) > 0 || len(p.Fees.Missing) == 0 {
		return investments.Fee{}
	}
	return p.Fees.Missing[0]
}

// feeless says how many holdings have no fee once some have one, and leads to the form of each.
func feeless(ctx context.Context, data rx.Getter[sheet]) h.Node {
	count := func(t *rx.Track) string {
		if fees := data(t).Fees; fees.Unknown > 0 && len(fees.Rows) > 0 {
			return design.Plural(ctx, "web.investments.fees.missing", fees.Unknown)
		}
		return ""
	}
	return h.IfElse(func(t *rx.Track) bool { return data(t).CanEdit && count(t) != "" }, func(ctx context.Context) h.Node {
		return kit.Disclosure(ctx, kit.DisclosureOpts{
			Common: kit.Common{ID: "feeless"}, Quiet: true, Summary: kit.Fn(count),
			Body: func(ctx context.Context) h.Node {
				return h.Fragment(
					says(ctx, rx.Const([]design.Sentence{design.Say("web.investments.fees.missing.how")})),
					design.Rows(ctx, design.RowsOpts{Label: kit.Fn(count), Plain: true, Limit: atFirst, Rows: func(t *rx.Track) []design.Row {
						rows := make([]design.Row, len(data(t).Fees.Missing))
						for i, fee := range data(t).Fees.Missing {
							rows[i] = design.Row{ID: "fee-" + fee.HoldingID, Title: fee.Name, Href: pageOf("", editKey, fee.HoldingID)}
						}
						return rows
					}}),
				)
			},
		})
	}, func(context.Context) h.Node { return note(count) })
}

func costs(ctx context.Context, fees investments.Fees) []design.Sentence {
	switch {
	case len(fees.Rows) == 0:
		return []design.Sentence{design.Say("web.investments.fees.none")}
	case len(fees.Yearly.Missing) > 0:
		return []design.Sentence{design.Say("web.investments.fees.says", figure("amount", whole(fees.Yearly.Amount))), design.Say("web.investments.answer.partial", currencies(ctx, fees.Yearly.Missing))}
	}
	return []design.Sentence{design.Say("web.investments.fees.says", figure("amount", whole(fees.Yearly.Amount)))}
}
