// SPDX-License-Identifier: MIT

package rules

import (
	"context"
	"slices"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func (p *page) opening(ctx context.Context, t *rx.Track) *design.Opening {
	if p.look(t).names {
		names, _ := p.names.Get(t)
		if names.Count == 0 {
			return nil
		}
		return &design.Opening{Answer: []design.Sentence{design.SayCount("web.rules.answer.names", names.Count, number("names", names.Count))}}
	}
	s, ok := p.data.Get(t)
	if !ok {
		return nil
	}
	out := standing(s.Page)
	for _, trouble := range s.Troubles {
		out.Attention = append(out.Attention, p.attention(ctx, s, trouble))
	}
	return out
}

func number(name string, n int) design.Part {
	return design.Figure(name, strconv.Itoa(n), design.Plain)
}

// standing says how well the rules cover the transactions.
func standing(page rules.Page) *design.Opening {
	now, out := page.Standing, &design.Opening{}
	switch now.Case {
	case rules.NoRules:
		if ready := now.Ready; ready > 0 {
			out.Answer = []design.Sentence{design.SayCount("web.rules.answer.none", ready, number("ready", ready))}
		}
		return out
	case rules.Some:
		out.Answer = []design.Sentence{design.SayCount("web.rules.answer.some", now.Counted, number("covered", now.Covered))}
	default:
		out.Answer = []design.Sentence{design.Say("web.rules.answer." + string(now.Case))}
	}
	if now.Uncategorized > 0 {
		out.Answer = append(out.Answer, design.SayCount("web.rules.answer.open", now.Uncategorized, number("open", now.Uncategorized)))
		out.Links = []widgets.Action{{ID: "uncategorized", Label: kit.Msg("web.rules.answer.show"), Href: uncategorized(page)}}
	}
	if now.Fillable > 0 {
		out.Answer = append(out.Answer, design.SayCount("web.rules.answer.fillable", now.Fillable, number("fillable", now.Fillable)))
		if page.CanEdit {
			out.Links = append(out.Links, widgets.Action{ID: "fill", Label: kit.Msg("web.rules.answer.fill"), Href: panel{verb: openVerb, id: pastID}.href()})
		}
	}
	return out
}

// attention is a trouble with the action that settles it.
func (p *page) attention(ctx context.Context, s sheet, trouble rules.Trouble) design.Attention {
	ruleName := s.name(ctx, trouble.RuleID, trouble.Rule)
	out := design.Attention{ID: "trouble-" + trouble.RuleID, Tone: tone(trouble.Kind), Text: design.Say("web.rules.trouble."+string(trouble.Kind),
		design.Word("rule", ruleName), design.Word("other", s.name(ctx, trouble.OtherID, trouble.Other)))}
	edit := panel{verb: editVerb, id: trouble.RuleID}.href()
	actionKey := "fix.choose"
	switch trouble.Kind {
	case rules.Hidden:
		actionKey = "fix.up"
		out.Action = widgets.Action{ID: "up", Label: kit.Msg("web.rules.fix.up"), OnClick: func() { p.move(trouble.RuleID, &trouble.OtherID) }}
	case rules.Double:
		actionKey = "fix.delete"
		out.Action = widgets.Action{ID: "delete", Label: kit.Msg("web.rules.fix.delete"), OnClick: func() { p.remove(trouble.RuleID) }}
	case rules.Unreadable:
		actionKey = "fix.limit"
		out.Action = widgets.Action{ID: "limit", Label: kit.Msg("web.rules.fix.limit"), Href: edit}
	default:
		out.Action = widgets.Action{ID: "choose", Label: kit.Msg("web.rules.fix.choose"), Href: edit}
	}
	if !s.CanEdit {
		actionKey = "fix.look"
		out.Action = widgets.Action{ID: "look", Label: kit.Msg("web.rules.fix.look"), Href: panel{verb: openVerb, id: trouble.RuleID}.href()}
	}
	out.Action.Attrs = []h.Item{h.Aria("label", say(ctx, "action", i18n.Str("action", say(ctx, actionKey)), i18n.Str("name", ruleName)))}
	return out
}

func tone(kind rules.TroubleKind) design.Tone {
	if kind == rules.Hidden || kind == rules.Double {
		return design.Watch
	}
	return design.Bad
}

// name is how a sentence calls a rule. One without a text is called by what it fits.
func (s sheet) name(ctx context.Context, id, text string) string {
	i := slices.IndexFunc(s.Rules, func(row rules.Row) bool { return row.ID == id })
	if text != "" || i < 0 {
		return text
	}
	return title(ctx, s.Rules[i])
}
