// SPDX-License-Identifier: MIT

package networth

import (
	"context"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/charts"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func own(ctx context.Context, page rx.Getter[networth.Page]) h.Node {
	return side(ctx, "own", widgets.Action{ID: "accounts", Label: kit.Msg("web.networth.accounts"), Href: accountsPage},
		func(t *rx.Track) []design.Sentence { return owned(page(t)) },
		func(t *rx.Track) []networth.Part { return page(t).Own.Parts })
}

func owe(ctx context.Context, page rx.Getter[networth.Page]) h.Node {
	return side(ctx, "owe", widgets.Action{ID: "debts", Label: kit.Msg("web.networth.debts"), Href: "/debt"},
		func(t *rx.Track) []design.Sentence { return owed(page(t)) },
		func(t *rx.Track) []networth.Part { return page(t).Owe.Parts })
}

// side is one side of the balance sheet: a sentence, and a bar with the kinds of accounts in it.
func side(ctx context.Context, id string, link widgets.Action, sentences rx.Getter[[]design.Sentence], parts rx.Getter[[]networth.Part]) h.Node {
	link.Variant = kit.Ghost
	title := kit.Msg("web.networth." + id)
	return widgets.Panel(ctx, widgets.PanelOpts{
		Common: kit.Common{ID: id}, Title: title, HeadingLevel: 2, HeaderActions: []widgets.Action{link},
		Body: func(ctx context.Context) h.Node {
			return h.Fragment(says(sentences), h.If(func(t *rx.Track) bool { return len(parts(t)) > 0 }, func(ctx context.Context) h.Node {
				return charts.ShareBar(ctx, charts.ShareBarOpts{
					Common: kit.Common{AriaLabel: title}, Shares: func(t *rx.Track) []charts.Share { return shares(parts(t)) },
				})
			}))
		},
	})
}

func shares(parts []networth.Part) []charts.Share {
	out := make([]charts.Share, len(parts))
	for i, part := range parts {
		out[i] = charts.Share{ID: string(part.Kind), Label: kit.Msg("web.networth.kind." + string(part.Kind)), Value: float64(part.Percent), Text: kit.Lit(design.AmountText(part.Amount))}
	}
	return out
}

// owned says what is owned and how long the part of it that can be spent would last.
func owned(p networth.Page) []design.Sentence {
	amount := design.Figure("amount", design.AmountText(p.Own.Total.Amount), design.Plain)
	out := []design.Sentence{design.Say("web.networth.own.says", amount)}
	if missing := p.Own.Total.Missing; len(missing) > 0 {
		out = append(out, design.Say("web.networth.side.partial", currencies(missing)))
	}
	if !p.Reserve.Known {
		return out
	}
	key := "web.networth.own.months"
	switch {
	case p.Reserve.Tenths < 10:
		key = "web.networth.own.short"
	case p.Reserve.Tenths == 10:
		key = "web.networth.own.month"
	}
	out = append(out, design.Say(key, design.Word("months", tenths(p.Reserve.Tenths))))
	if missing := p.Reserve.Spending.Missing; len(missing) > 0 {
		out = append(out, design.Say("web.networth.own.missing", currencies(missing)))
	}
	return out
}

// tenths writes a number of tenths: "4.2", or "4" when nothing follows the point.
func tenths(n int64) string {
	text := strconv.FormatInt(n/10, 10)
	if rest := n % 10; rest != 0 {
		text += "." + strconv.FormatInt(rest, 10)
	}
	return text
}

func owed(p networth.Page) []design.Sentence {
	total := p.Owe.Total
	amount := design.Figure("amount", design.AmountText(total.Amount), design.Plain)
	out := design.Say("web.networth.owe.says", amount)
	switch {
	case total.Amount.IsZero():
		out = design.Say("web.networth.owe.none")
	case p.DebtPercent != nil:
		out = design.Say("web.networth.owe.share", amount, design.Word("percent", strconv.FormatInt(*p.DebtPercent, 10)))
	}
	if len(total.Missing) == 0 {
		return []design.Sentence{out}
	}
	return []design.Sentence{out, design.Say("web.networth.side.partial", currencies(total.Missing))}
}
