// SPDX-License-Identifier: MIT

package documents

import (
	"context"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// opening says whether everything from the bank is in, and what to look at.
func (l *list) opening(ctx context.Context, page documents.Page) *design.Opening {
	says := answer(ctx, page)
	if says == nil {
		return nil
	}
	out := &design.Opening{Answer: says}
	for _, concern := range page.Concerns {
		out.Attention = append(out.Attention, l.concern(ctx, page, concern))
	}
	return out
}

func answer(ctx context.Context, page documents.Page) []design.Sentence {
	a := page.Answer
	account := design.Figure("account", a.Account, design.Plain)
	switch a.Case {
	case documents.Waiting:
		if a.Count != 1 {
			return []design.Sentence{design.SayCount("web.documents.answer.waitingMany", a.Count)}
		}
		first := design.Say("web.documents.answer.waiting", design.Figure("file", fileName(ctx, a.File), design.Plain))
		switch {
		case a.Need == 0 && a.Account == "":
			return []design.Sentence{first}
		case a.Need == 0:
			return []design.Sentence{first, design.Say("web.documents.answer.ready")}
		}
		return []design.Sentence{first, design.SayCount("web.documents.answer.need", a.Need, design.Word("total", number(a.Lines)))}
	case documents.Behind:
		return []design.Sentence{
			design.Say("web.documents.answer.through", account, design.Figure("day", design.Day(ctx, a.Through, page.Today), design.Watch)),
			design.Say("web.documents.answer.others", design.Word("day", design.Day(ctx, a.Others, page.Today))),
		}
	case documents.Current:
		day := design.Figure("day", design.Day(ctx, a.Through, page.Today), design.Plain)
		if a.Count == 1 {
			return []design.Sentence{design.Say("web.documents.answer.through", account, day)}
		}
		return []design.Sentence{design.SayCount("web.documents.answer.all", a.Count, day)}
	case documents.Receipts:
		return []design.Sentence{countWithLast(ctx, page, "web.documents.answer.receipts")}
	case documents.Unknown:
		return []design.Sentence{countWithLast(ctx, page, "web.documents.answer.unknown")}
	}
	return nil
}

// countWithLast says how many files are in and on which day the newest one came.
func countWithLast(ctx context.Context, page documents.Page, key string) design.Sentence {
	if page.Answer.Last.IsZero() {
		return design.SayCount(key, page.Answer.Count)
	}
	return design.SayCount(key+"Last", page.Answer.Count, design.Figure("day", design.Day(ctx, page.Answer.Last, page.Today), design.Plain))
}

func (l *list) concern(ctx context.Context, page documents.Page, c documents.Concern) design.Attention {
	out := design.Attention{
		ID: string(c.Kind) + c.ImportID + c.AccountID, Tone: design.Watch,
		Action: widgets.Action{ID: "look", Label: kit.Msg("web.documents.do.look"), OnClick: func() { l.open(design.OpenKey, c.ImportID) }},
	}
	amount := design.Figure("amount", design.AmountText(c.Amount), design.Plain)
	switch c.Kind {
	case documents.ConcernShort, documents.ConcernOver:
		out.Text = design.Say("web.documents.need."+string(c.Kind), design.Word("file", fileName(ctx, c.File)), amount)
	case documents.ConcernGap:
		out.Text = design.Say("web.documents.need.gap", design.Word("account", c.Name), amount,
			design.Word("from", design.Day(ctx, c.From, page.Today)), design.Word("to", design.Day(ctx, c.To, page.Today)))
		out.Action = widgets.Action{}
		if page.CanEdit {
			out.Action = widgets.Action{ID: "add", Label: kit.Msg("web.documents.new"), OnClick: func() { l.open(design.OpenKey, design.OpenNew, accountKey, c.AccountID) }}
		}
	case documents.ConcernReceipt:
		out.Text = design.Say("web.documents.need.receipt", design.Word("shop", c.Name), amount)
	}
	return out
}
