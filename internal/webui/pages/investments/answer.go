// SPDX-License-Identifier: MIT

package investments

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// opening is nil until the page has loaded, and when there is no account to say anything about.
func opening(ctx context.Context, s sheet, loaded bool) *design.Opening {
	if !loaded || s.gone || s.Empty {
		return nil
	}
	return &design.Opening{Answer: answer(ctx, s.Page), Links: links(ctx, s.Page), Attention: append(unclear(ctx, s.Page), attention(ctx, s.Page)...)}
}

// answer is what the investments are worth, and what they gained. What is left out takes the place of
// the gain, because a partial total must not look complete.
func answer(ctx context.Context, p investments.Page) []design.Sentence {
	o := p.Opening
	switch o.Way {
	case investments.NoRates:
		return []design.Sentence{design.Say("web.investments.answer.noRate", currencies(ctx, o.Worth.Missing))}
	case investments.NoneOwned:
		return []design.Sentence{design.Say("web.investments.answer.noneOwned", design.Word("name", p.Name))}
	case investments.NoneCounted:
		return []design.Sentence{design.Say("web.investments.answer.noneCount")}
	}
	worth := figure("amount", whole(o.Worth.Amount))
	first := design.Say("web.investments.answer.worth", worth)
	if p.Name != "" {
		first = design.Say("web.investments.answer.worth.one", worth, design.Word("name", p.Name))
	}
	out := []design.Sentence{first}
	if missing := o.Worth.Missing; len(missing) > 0 {
		return append(out, design.Say("web.investments.answer.partial", currencies(ctx, missing)))
	}
	switch o.Way {
	case investments.NoCost:
		return append(out, design.Say("web.investments.answer.noCost"))
	case investments.NoHoldings:
		return append(out, lastYear(o)...)
	}
	out = append(out, design.Say("web.investments.answer."+string(o.Way), figure("amount", whole(o.Gain.Amount))))
	if o.Unknown > 0 {
		out = append(out, design.SayCount("web.investments.answer.unknown", o.Unknown))
	}
	return out
}

// lastYear stands in for the gain while nobody has said what the accounts hold.
func lastYear(o investments.Opening) []design.Sentence {
	if o.LastYear == nil || o.LastYear.IsZero() {
		return nil
	}
	key := "web.investments.answer.earned"
	if o.LastYear.IsNegative() {
		key = "web.investments.answer.lost"
	}
	return []design.Sentence{design.SayCount(key, o.Months, figure("amount", whole(*o.LastYear)))}
}

func links(ctx context.Context, p investments.Page) []widgets.Action {
	if !p.CanEdit {
		return nil
	}
	var out []widgets.Action
	if o := p.Opening; o.OldPrices > 0 {
		key := "web.investments.old"
		if o.OldPrices == o.Prices {
			key = "web.investments.old.all"
		}
		key += why(p)
		out = append(out, widgets.Action{ID: "old", Label: kit.Lit(plural(ctx, key, o.OldPrices, design.Count("total", o.Prices))), Href: openAddress(pricesWord)})
	}
	if o := p.Opening; o.OldBalances > 0 {
		out = append(out, widgets.Action{ID: "check", Label: kit.Lit(plural(ctx, "web.investments.check", o.OldBalances)), Href: confirmBalances})
	}
	if missing := p.Opening.Worth.Missing; len(missing) > 0 {
		out = append(out, widgets.Action{ID: "rate", Label: kit.Msg("web.investments.rate", i18n.Str("currencies", joinCurrencies(ctx, missing))), Href: currencyRates})
	}
	return out
}

// why ends the key of the link to the prices: whether all prices that need a look have no date, or some.
func why(p investments.Page) string {
	none, other := false, false
	for _, account := range p.Accounts {
		for _, row := range account.Rows {
			switch {
			case row.Expired:
			case row.Price == nil || row.Old && !row.Priced.IsZero():
				other = true
			case row.Priced.IsZero():
				none = true
			}
		}
	}
	switch {
	case none && other:
		return ".some"
	case none:
		return ".undated"
	}
	return ""
}

// attention names the accounts whose two figures contradict each other.
func attention(ctx context.Context, p investments.Page) []design.Attention {
	if !p.CanEdit {
		return nil
	}
	out := make([]design.Attention, len(p.Behind))
	for i, b := range p.Behind {
		out[i] = design.Attention{
			ID: "behind-" + b.AccountID, Tone: design.Watch,
			Text: design.Say("web.investments.behind", design.Word("account", b.Account), design.Word("balance", exact(b.Balance)), design.Word("value", exact(b.Holdings))),
			Action: widgets.Action{
				ID: "update-" + b.AccountID, Label: kit.Msg("web.investments.behind.update"),
				Href:  pageOf(accountsPage, "confirm", b.AccountID),
				Attrs: []h.Item{kit.Msg("web.investments.behind.updateOf", i18n.Str("account", b.Account)).Attr(ctx, "aria-label")},
			},
		}
	}
	return out
}
