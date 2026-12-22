// SPDX-License-Identifier: MIT

package networth

import (
	"context"
	"net/url"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The addresses this page sends people to.
const (
	accountsPage    = "/accounts"
	confirmBalances = "/accounts?open=confirm"
	currencyRates   = "/settings?view=currencies"
)

// direction is a way net worth went, seen from above zero or from below.
type direction struct {
	way   networth.Way
	below bool
}

var answers = map[direction]string{
	{networth.Up, false}:          "web.networth.answer.up",
	{networth.Down, false}:        "web.networth.answer.down",
	{networth.Same, false}:        "web.networth.answer.same",
	{networth.Started, false}:     "web.networth.answer.started",
	{networth.Up, true}:           "web.networth.answer.better",
	{networth.Down, true}:         "web.networth.answer.worse",
	{networth.Same, true}:         "web.networth.answer.belowSame",
	{networth.Started, true}:      "web.networth.answer.belowStarted",
	{networth.NoRates, false}:     "web.networth.answer.noRate",
	{networth.NoneCounted, false}: "web.networth.answer.none",
}

// opening is nil until the page has loaded, and when there is no account to say anything about.
func opening(ctx context.Context, p networth.Page, loaded bool) *design.Opening {
	if !loaded || p.Empty {
		return nil
	}
	return &design.Opening{Answer: answer(ctx, p), Links: links(ctx, p), Attention: attention(ctx, p)}
}

// answer is what the household is worth, and why that changed. What is left out takes the place of
// the reason, because a partial total must not look complete.
func answer(ctx context.Context, p networth.Page) []design.Sentence {
	a := p.Answer
	out := []design.Sentence{design.Say(answers[direction{a.Way, a.Below}],
		design.Figure("amount", design.AmountText(a.Amount), design.Plain), design.Figure("change", design.AmountText(a.Change), design.Plain),
		design.Word("day", opened(ctx, p)), currencies(p.Net.Missing))}
	switch {
	case p.Counted == 0:
	case len(p.Net.Missing) > 0:
		out = append(out, design.Say("web.networth.answer.partial", currencies(p.Net.Missing)))
	case a.Reason != nil:
		out = append(out, design.Say("web.networth.reason."+string(a.Reason.Kind)+"."+string(a.Way), design.Word("amount", design.AmountText(a.Reason.Amount))))
	}
	return out
}

func links(ctx context.Context, p networth.Page) []widgets.Action {
	var out []widgets.Action
	if len(p.Old) > 0 && p.CanEdit {
		out = append(out, widgets.Action{ID: "check", Label: kit.Lit(plural(ctx, "web.networth.check", len(p.Old))), Href: confirmBalances})
	}
	if missing := p.Net.Missing; len(missing) > 0 && p.CanEdit {
		out = append(out, widgets.Action{ID: "rate", Label: kit.Msg("web.networth.rate", i18n.Str("currencies", strings.Join(missing, ", "))), Href: currencyRates})
	}
	return out
}

// attention doubts the answer itself: most of it rests on a balance that nobody checked for a while.
func attention(ctx context.Context, p networth.Page) []design.Attention {
	if !p.LargestOld || !p.CanEdit {
		return nil
	}
	text := largest(ctx, p, "web.networth.old")
	if p.Largest.Checked.IsZero() {
		text = largest(ctx, p, "web.networth.old.never")
	}
	return []design.Attention{{ID: "old", Tone: design.Watch, Text: text, Action: widgets.Action{
		ID: "update", Label: kit.Msg("web.networth.old.update"), Href: confirmAddress(p.Largest.ID),
	}}}
}

// largest is a sentence about the account that makes up a third or more of everything owned.
func largest(ctx context.Context, p networth.Page, key string) design.Sentence {
	return design.Say(key, design.Word("account", p.Largest.Name), design.Word("percent", strconv.FormatInt(p.Largest.Percent, 10)),
		design.Word("day", design.Day(ctx, p.Largest.Checked, p.Today)))
}

func confirmAddress(id string) string { return accountsPage + "?confirm=" + url.QueryEscape(id) }
