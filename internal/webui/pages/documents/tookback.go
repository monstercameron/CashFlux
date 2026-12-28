// SPDX-License-Identifier: MIT

package documents

import (
	"context"
	"net/url"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// tookBackSays says that the bank took a payment back, what becomes of it, and what goes along when it is taken out.
func tookBackSays(ctx context.Context, back documents.TookBack, today time.Time) []design.Sentence {
	if back.Payment == nil {
		return []design.Sentence{design.Say("web.documents.took.several")}
	}
	about := func(key string) design.Sentence {
		return design.Say(key, design.Figure("name", back.Payment.Name, design.Plain),
			design.Figure("amount", design.AmountText(back.Payment.Amount), design.Plain), design.Word("day", design.Day(ctx, back.Payment.Day, today)))
	}
	out := []design.Sentence{about("web.documents.took.there")}
	switch back.Answer {
	case documents.Leave:
		return []design.Sentence{about("web.documents.took.stays")}
	case documents.TakeOut:
		out[0] = about("web.documents.took.goes")
	}
	if back.Side != nil {
		key := "web.documents.took.side"
		if back.SideStays {
			key = "web.documents.took.sideStays"
		}
		out = append(out, design.Say(key, design.Word("account", back.Side.Account)))
	}
	if back.Matched {
		out = append(out, design.Say("web.documents.took.matched"))
	}
	return out
}

// tookBackNote is the same in one text, for the row of the line.
func tookBackNote(ctx context.Context, back documents.TookBack, today time.Time) string {
	var out []string
	for _, sentence := range tookBackSays(ctx, back, today) {
		out = append(out, sentence.String(ctx))
	}
	return strings.Join(out, " ")
}

// tookBack shows a line whose payment the bank took back, with the choice to take it out.
func (r *review) tookBack(ctx context.Context, now documents.Review, line documents.Line, close func()) h.Node {
	back := *line.TookBack
	o := design.RecordOpts{
		Answer:   func(t *rx.Track) []design.Sentence { return tookBackSays(ctx, back, design.Use(ctx).Today(t)) },
		Sections: []design.Section{lineRows(now, line), inFile(line)},
	}
	if now.CanEdit {
		for _, choice := range tookBackChoices(back) {
			o.Actions = append(o.Actions, widgets.Action{ID: choice.id, Label: kit.Msg("web.documents.do." + choice.id), OnClick: func() {
				r.decide(ctx, documents.Decision{Kind: choice.kind}, close, line.ID)
			}})
		}
	}
	return design.Record(ctx, o)
}

// tookBackRow gives the row of such a line the same choices.
func (r *review) tookBackRow(ctx context.Context, line documents.Line, out *design.Row) {
	for _, choice := range tookBackChoices(*line.TookBack) {
		out.Actions = append(out.Actions, widgets.Action{ID: choice.id, Label: kit.Msg("web.documents.do." + choice.id), Variant: kit.Ghost, OnClick: func() {
			r.decide(ctx, documents.Decision{Kind: choice.kind}, nil, line.ID)
		}})
		out.ActionLabels = append(out.ActionLabels, kit.Msg("web.documents.do."+choice.id+".of", i18n.Str("name", out.Title)))
	}
}

type tookBackChoice struct {
	id   string
	kind documents.DecisionKind
}

// tookBackChoices are the answers there are now. None of them is chosen for the person.
func tookBackChoices(back documents.TookBack) []tookBackChoice {
	keep := tookBackChoice{"keep", documents.Leave}
	switch {
	case back.Answer != "":
		return []tookBackChoice{{"ask", documents.Again}}
	case back.Payment == nil:
		return []tookBackChoice{keep}
	}
	return []tookBackChoice{{"takeOut", documents.TakeOut}, keep}
}

// tookBackAttention leads to the first line of those that nobody has answered yet.
func (r *review) tookBackAttention(now documents.Review) []design.Attention {
	for _, line := range now.Lines.Left {
		if line.TookBack != nil && line.TookBack.Answer == "" {
			return []design.Attention{{
				ID: "took-back", Tone: design.Watch, Text: design.SayCount("web.documents.review.tookBack", now.TookBack),
				Action: widgets.Action{ID: "look", Label: kit.Msg("web.documents.do.look"), OnClick: func() { r.open(lineKey, line.ID) }},
			}}
		}
	}
	return nil
}

// unsettledAttention names the payments that were pending and that this file does not have any more. They are no lines of
// the file, so each leads to the payment itself.
func unsettledAttention(ctx context.Context, now documents.Review) []design.Attention {
	out := make([]design.Attention, len(now.Unsettled))
	for i, payment := range now.Unsettled {
		out[i] = design.Attention{
			ID: "unsettled-" + payment.TransactionID, Tone: design.Watch,
			Text: design.Say("web.documents.review.unsettled", design.Figure("name", payment.Name, design.Plain),
				design.Figure("amount", design.AmountText(payment.Amount), design.Plain), design.Word("day", design.Day(ctx, payment.Day, now.Today))),
			Action: widgets.Action{ID: "look", Label: kit.Msg("web.documents.do.look"),
				Href: "/transactions?" + design.OpenKey + "=" + url.QueryEscape(payment.TransactionID)},
			ActionLabel: kit.Msg("web.documents.do.look.of", i18n.Str("name", payment.Name)),
		}
	}
	return out
}
