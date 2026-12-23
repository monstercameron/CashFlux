// SPDX-License-Identifier: MIT

package rules

import (
	"context"
	"net/url"
	"slices"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// sources is the picture of the page: every transaction of the last 12 months in one bar, by what
// covers it. Without a rule that covers one there is nothing to compare.
func (p *page) sources(s rx.Getter[sheet]) h.Node {
	drawn := func(t *rx.Track) bool {
		parts := s(t).Standing.Parts
		return len(parts) > 1 && parts[0].Kind == rules.PartRule
	}
	return h.If(drawn, func(ctx context.Context) h.Node {
		return design.Showpiece(ctx, design.ShowpieceOpts{
			ID: "sources", Title: kit.Fn(func(t *rx.Track) string { return busiest(ctx, s(t)) }),
			Picture: design.SharesPicture(func(t *rx.Track) []design.SharePart { return shares(ctx, s(t)) }),
			Pointed: p.pointed, ChooseLabel: kit.Msg("web.rules.sources.show"),
			CanChoose: func(id string) bool { return s(rx.Untracked()).isRule(id) },
			Choose:    func(id string) { p.open(panel{verb: openVerb, id: id}) },
		})
	})
}

// busiest is the message of the picture: the rule that covers most.
func busiest(ctx context.Context, s sheet) string {
	parts := s.Standing.Parts
	if len(parts) == 0 {
		return ""
	}
	return plural(ctx, "sources.most", parts[0].Count, i18n.Str("rule", s.name(ctx, parts[0].RuleID, parts[0].Text)))
}

func shares(ctx context.Context, s sheet) []design.SharePart {
	out := make([]design.SharePart, len(s.Standing.Parts))
	for i, part := range s.Standing.Parts {
		out[i] = design.SharePart{ID: partID(part), Name: s.partName(ctx, part), Count: part.Count, Value: plural(ctx, "names.count", part.Count)}
		switch part.Kind {
		case rules.PartRule:
			out[i].Note = goesTo(ctx, rules.Does{Category: part.Category})
		case rules.PartHand:
			out[i].Rest = true
		case rules.PartOpen:
			out[i].Tone = design.Watch
		}
	}
	return out
}

// isRule says whether a part is one rule, which can be opened.
func (s sheet) isRule(id string) bool {
	return slices.ContainsFunc(s.Standing.Parts, func(part rules.Part) bool { return part.Kind == rules.PartRule && part.RuleID == id })
}

// partID is the id of the rule, so that its row and its part belong together, or else the kind.
func partID(part rules.Part) string {
	if part.Kind == rules.PartRule {
		return part.RuleID
	}
	return string(part.Kind)
}

func (s sheet) partName(ctx context.Context, part rules.Part) string {
	switch part.Kind {
	case rules.PartRule:
		return s.name(ctx, part.RuleID, part.Text)
	case rules.PartOthers:
		return plural(ctx, "sources.others", part.Rules)
	}
	return say(ctx, "sources."+string(part.Kind))
}

// uncategorized is the address of the transactions of the last 12 months without a category.
func uncategorized(page rules.Page) string {
	return "/transactions?" + url.Values{categoryKey: {"none"}, "from": {page.Since.Format(time.DateOnly)}, "to": {page.Today.Format(time.DateOnly)}}.Encode()
}
