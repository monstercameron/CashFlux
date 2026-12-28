// SPDX-License-Identifier: MIT

package networth

import (
	"context"
	"strconv"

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
	debtPage        = "/debt"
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
func opening(ctx context.Context, p networth.Page, memberID string, loaded bool) *design.Opening {
	if !loaded || p.Empty {
		return nil
	}
	return &design.Opening{Answer: answer(ctx, p), Links: links(ctx, p, memberID)}
}

// answer is what the household is worth and how much that is more or less than before. What casts
// doubt on the figure is said right after it. The reasons have their own picture.
func answer(ctx context.Context, p networth.Page) []design.Sentence {
	a := p.Answer
	key := answers[direction{a.Way, a.Below}]
	if p.Member != "" && p.Counted > 0 {
		key += ".member"
	}
	out := []design.Sentence{design.Say(key, design.Word("member", p.Member),
		design.Figure("amount", whole(a.Amount), design.Plain), design.Figure("change", whole(a.Change), design.Plain),
		design.Word("day", opened(p)), currencies(ctx, p.Missing))}
	if p.Counted == 0 {
		return out
	}
	if len(p.Missing) > 0 {
		out = append(out, design.Say("web.networth.answer.partial", currencies(ctx, p.Missing)))
	}
	switch {
	case p.LargestOld && p.Largest.Checked.IsZero():
		out = append(out, largest(ctx, p, "web.networth.old.never"))
	case p.LargestOld:
		out = append(out, largest(ctx, p, "web.networth.old"))
	case len(p.Old) > 0:
		out = append(out, design.SayCount("web.networth.doubt", len(p.Old)))
	}
	return out
}

func links(ctx context.Context, p networth.Page, memberID string) []widgets.Action {
	var out []widgets.Action
	if len(p.Old) > 0 && p.CanEdit {
		out = append(out, widgets.Action{ID: "confirm", Label: kit.Lit(design.Plural(ctx, "web.networth.confirm", len(p.Old))), Href: design.ForMember(confirmBalances, memberID)})
	}
	if missing := p.Missing; len(missing) > 0 && p.CanEdit {
		out = append(out, widgets.Action{ID: "rate", Label: kit.Msg("web.networth.rate", i18n.Str("currencies", joinCurrencies(ctx, missing))), Href: currencyRates})
	}
	counts := design.Plural(ctx, "web.networth.counts.all", p.InUse)
	if p.Counted < p.InUse {
		counts = design.Plural(ctx, "web.networth.counts.some", p.InUse, design.Count("counted", p.Counted))
	}
	return append(out, widgets.Action{ID: "counts", Label: kit.Lit(counts), Href: openAddress(openCounts)})
}

// largest is a sentence about the account that makes up a third or more of everything owned.
func largest(ctx context.Context, p networth.Page, key string) design.Sentence {
	return design.Say(key, design.Word("account", p.Largest.Name), design.Word("percent", strconv.FormatInt(p.Largest.Percent, 10)),
		design.Word("day", design.Day(ctx, p.Largest.Checked, p.Today)))
}
