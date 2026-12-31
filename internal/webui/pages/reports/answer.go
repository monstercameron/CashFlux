// SPDX-License-Identifier: MIT

package reports

import (
	"context"
	"maps"
	"net/url"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The addresses this page sends people to.
const (
	transactionsPage = "/transactions"
	budgetsPage      = "/budgets"
	eventsPage       = "/events"
	currencyRates    = "/settings?view=currencies"
)

// opening is nil until the page has loaded, and when there is no transaction to say anything about.
func opening(ctx context.Context, p reports.Page, loaded bool, scope url.Values) *design.Opening {
	if !loaded || p.Empty {
		return nil
	}
	return &design.Opening{Answer: answer(ctx, p), Links: links(ctx, p), Attention: attention(ctx, p, scope)}
}

// answer is what was spent and how that compares, and then the first thing to know about it. What is
// left out comes before any reason, because a partial total must not look complete.
func answer(ctx context.Context, p reports.Page) []design.Sentence {
	a := p.Answer
	key := string(a.Case)
	if a.Case == reports.Compared {
		key = string(a.Change.Way)
	}
	out := []design.Sentence{design.Say("web.reports.answer."+key,
		design.Figure("amount", whole(a.Amount), design.Plain), design.Figure("change", whole(a.Change.By), design.Plain),
		design.Word("when", when(ctx, p)), design.Word("than", than(ctx, p)), design.Word("currencies", design.Listed(ctx, leftOut(p))))}
	if a.Because == "" || a.Case == reports.NoRates {
		return out
	}
	amount := a.Difference
	switch a.Because {
	case reports.Grew, reports.Fell:
		amount = a.Line.Change.By
	case reports.Largest:
		amount = a.Line.Amount
	}
	because := string(a.Because)
	if a.Because == reports.Largest && a.Line.Kind == reports.NoValue {
		because += ".none"
	}
	return append(out, design.Say("web.reports.because."+because, design.Word("amount", whole(amount)),
		design.Word("name", lineName(ctx, a.Line, reports.ByCategory)), design.Word("currencies", design.Listed(ctx, leftOut(p)))))
}

// leftOut returns all unique currencies without a rate across spending, income, comparison, and transfers.
func leftOut(p reports.Page) []string {
	var partsMissing []string
	if p.Parts != nil {
		partsMissing = p.Parts.Missing
	}
	return design.Together(p.Out.Missing, p.In.Missing, p.BeforeMissing, partsMissing)
}

func links(ctx context.Context, p reports.Page) []widgets.Action {
	out := []widgets.Action{{ID: "basis", Label: kit.Msg("web.reports.basis"), Href: openAddress(openBasis)}}
	if p.Answer.Case == reports.NothingSpent {
		out = append(out, widgets.Action{ID: "all", Label: kit.Msg("web.reports.all"), Href: "/reports?" + monthsKey + "=" + allTime})
	}
	if codes := leftOut(p); len(codes) > 0 && p.CanEdit {
		out = append(out, addRate(ctx, codes))
	}
	return out
}

// addRate leads to where somebody can add the exchange rates that are missing.
func addRate(ctx context.Context, codes []string) widgets.Action {
	return widgets.Action{ID: "rate", Label: kit.Msg("web.reports.rate", i18n.Str("currencies", design.Listed(ctx, codes))), Href: currencyRates}
}

// attention is what puts the answer in doubt, for those who can do something about it.
func attention(ctx context.Context, p reports.Page, scope url.Values) []design.Attention {
	if !p.CanEdit {
		return nil
	}
	var out []design.Attention
	for _, check := range p.Checks {
		kind := string(check.Kind)
		amount, share := design.Figure("amount", whole(check.Amount), design.Plain), design.Word("percent", strconv.Itoa(check.Percent))
		a := design.Attention{ID: kind, Tone: design.Watch, Action: widgets.Action{ID: "check", Label: kit.Msg("web.reports.check." + kind + ".do")}}
		switch check.Kind {
		case reports.Transfers:
			a.Text = design.SayCount("web.reports.check.transfers", check.Count, amount)
			a.Action.Href = transactionsIn(p.Span, withFilters(scope, "review", "transfers"))
		case reports.Uncategorized:
			a.Text = design.Say("web.reports.check.uncategorized", amount, share)
			a.Action.Href = transactionsIn(p.Span, withFilters(scope, "category", reports.None, "side", "spending"))
		}
		out = append(out, a)
	}
	return out
}

func withFilters(base url.Values, pairs ...string) url.Values {
	out := make(url.Values, len(base)+len(pairs)/2)
	maps.Copy(out, base)
	for i := 0; i+1 < len(pairs); i += 2 {
		out.Set(pairs[i], pairs[i+1])
	}
	return out
}

// transactionsIn is the address of the transactions of a time that match some filters.
func transactionsIn(span reports.Span, filters url.Values) string {
	words := daysWords(span.From, span.To)
	for key, values := range filters {
		words[key] = values
	}
	return transactionsPage + "?" + words.Encode()
}
