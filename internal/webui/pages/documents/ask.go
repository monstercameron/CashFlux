// SPDX-License-Identifier: MIT

package documents

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// settled is a line that has its answer, with the way to take that back.
func (r *review) settled(ctx context.Context, now documents.Review, line documents.Line, close func()) h.Node {
	o := design.RecordOpts{Sections: []design.Section{lineRows(now, line), inFile(line)}, Answer: rx.Const([]design.Sentence{design.Say("web.documents.settled." + string(line.State))})}
	calledOff := line.State == documents.StateLeft && line.CalledOff != ""
	if calledOff {
		o.Answer = rx.Const([]design.Sentence{design.Say("web.documents.settled.calledOff", design.Word("word", line.CalledOff))})
	}
	switch {
	case now.CanEdit && calledOff:
		o.Actions = []widgets.Action{{ID: "anyway", Label: kit.Msg("web.documents.do.anyway"), OnClick: func() {
			r.decide(ctx, documents.Decision{Kind: documents.Separate}, close, line.ID)
		}}}
	case now.CanEdit:
		o.Actions = []widgets.Action{{ID: "again", Label: kit.Msg("web.documents.do.ask"), OnClick: func() {
			r.decide(ctx, documents.Decision{Kind: documents.Again}, close, line.ID)
		}}}
	}
	return design.Record(ctx, o)
}

// ask puts the question about a line. Every answer leads to the next question.
func (r *review) ask(ctx context.Context, now documents.Review, line documents.Line, close func()) h.Node {
	o := design.RecordOpts{Answer: func(t *rx.Track) []design.Sentence {
		on := now // a review can be open for days
		on.Today = design.Use(ctx).Today(t)
		out := []design.Sentence{question(ctx, on, line)}
		if line.Doubt == documents.DoubtPayment && len(line.PaidFrom) == 0 && line.Amount != nil && now.CanEdit {
			out = append(out, design.Say("web.documents.ask.noAccount", design.Word("currency", line.Amount.Currency)))
		}
		return out
	}}
	if line.Problem == "" {
		o.Sections = append(o.Sections, lineRows(now, line))
	}
	if len(line.Others) > 0 {
		o.Sections = append(o.Sections, design.Section{Title: kit.Msg("web.documents.ask.here"), Body: func(ctx context.Context) h.Node { return r.others(ctx, now, line) }})
	}
	o.Sections = append(o.Sections, inFile(line))
	if now.CanEdit {
		r.answers(ctx, &o, now, line)
	}
	return design.Record(ctx, o)
}

// question is the question about a line as a sentence.
func question(ctx context.Context, now documents.Review, line documents.Line) design.Sentence {
	switch {
	case line.Likely != nil:
		return design.Say("web.documents.ask.direction", design.Figure("amount", design.AmountText(line.Likely.Abs()), design.Plain))
	case line.Doubt == documents.DoubtUnreadable:
		return design.Say("web.documents.ask.unreadable", design.Word("why", problemText(ctx, line)))
	case line.Doubt == documents.DoubtDeleted:
		return design.Say("web.documents.ask.deleted", design.Word("day", design.Day(ctx, line.Deleted, now.Today)))
	case line.Doubt == documents.DoubtCalledOff:
		return design.Say("web.documents.ask.calledOff", design.Word("file", line.CalledOffIn), design.Word("word", line.CalledOff))
	case line.Doubt == documents.DoubtPayment && len(line.Others) == 0:
		return design.Say("web.documents.ask.noPayment")
	case line.Doubt == documents.DoubtPayment && now.Kind == documents.Receipt:
		return design.Say("web.documents.ask.payment")
	case line.Doubt == documents.DoubtPayment:
		return design.Say("web.documents.ask.order")
	case len(line.Others) == 0:
		return design.Say("web.documents.ask.what")
	}
	first, key := line.Others[0], "web.documents.ask."+string(line.Doubt)
	if line.KeepsAmount {
		key += ".keeps"
	}
	return design.Say(key, design.Figure("name", first.Name, design.Plain), design.Figure("amount", design.AmountText(first.Amount), design.Plain),
		design.Word("day", design.Day(ctx, first.Day, now.Today)), design.Word("account", first.Account), design.Word("shop", first.Shop))
}

// others are the transactions the line was compared with. With more than one, each has its button.
func (r *review) others(ctx context.Context, now documents.Review, line documents.Line) h.Node {
	return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.documents.ask.here"), Plain: true, Rows: func(t *rx.Track) []design.Row {
		out := make([]design.Row, len(line.Others))
		for i, other := range line.Others {
			out[i] = design.Row{
				ID: other.TransactionID, Title: other.Name, Total: &kernel.Total{Amount: other.Amount}, Signed: true,
				Facts: plainFacts(design.DayAlone(ctx, other.Day, design.Use(ctx).Today(t)), other.Account, other.Category, source(ctx, other)),
			}
			if len(line.Others) > 1 && now.CanEdit {
				out[i].Actions = []widgets.Action{{ID: "this", Label: kit.Msg("web.documents.do.this"), Variant: kit.Secondary, OnClick: func() {
					r.answer(ctx, line, documents.Decision{Kind: accepts(line.Doubt), TransactionID: other.TransactionID})
				}}}
				out[i].ActionLabels = []kit.Text{kit.Msg("web.documents.do.this.of", i18n.Str("name", other.Name))}
			}
		}
		return out
	}})
}

// accepts is the answer yes to a question.
func accepts(doubt documents.Doubt) documents.DecisionKind {
	if doubt == documents.DoubtTransfer {
		return documents.Transfer
	}
	return documents.Same
}

func (r *review) answer(ctx context.Context, line documents.Line, decision documents.Decision) {
	r.decide(ctx, decision, func() { r.next(line.ID) }, line.ID)
}

// yes is the button that accepts the one transaction a line was compared with.
var yes = map[documents.Doubt]string{
	documents.DoubtSame: "same", documents.DoubtSettled: "same", documents.DoubtTransfer: "transfer", documents.DoubtReceipt: "receipt", documents.DoubtPayment: "split",
}

// answers are the buttons for the question, the likeliest first.
func (r *review) answers(ctx context.Context, o *design.RecordOpts, now documents.Review, line documents.Line) {
	action := func(id string, decision documents.Decision) widgets.Action {
		return widgets.Action{ID: id, Label: kit.Msg("web.documents.do." + id), OnClick: func() { r.answer(ctx, line, decision) }}
	}
	if id := yes[line.Doubt]; id != "" && len(line.Others) == 1 {
		main := action(id, documents.Decision{Kind: accepts(line.Doubt), TransactionID: line.Others[0].TransactionID})
		o.Main = &main
	}
	leave := action("leave", documents.Decision{Kind: documents.Leave})
	switch line.Doubt {
	case documents.DoubtUnreadable:
		if line.Likely != nil {
			// None of them is the main button: the way that the other lines went says little about this one. The one
			// deposit in a file of payments is just such a line.
			o.Actions = []widgets.Action{action("cameIn", documents.Decision{Kind: documents.CameIn}), action("wentOut", documents.Decision{Kind: documents.WentOut}), leave}
		} else {
			o.Main = &widgets.Action{ID: "correct", Label: kit.Msg("web.documents.do.correct"), OnClick: func() { r.open(lineKey, correct+line.ID) }}
			o.Actions = []widgets.Action{leave}
		}
	case documents.DoubtDeleted:
		o.Actions = []widgets.Action{leave, action("addAgain", documents.Decision{Kind: documents.Separate})}
	case documents.DoubtCalledOff:
		o.Actions = []widgets.Action{leave, action("anyway", documents.Decision{Kind: documents.Separate})}
	case documents.DoubtTransfer:
		o.Actions = []widgets.Action{action("separate", documents.Decision{Kind: documents.Separate}), leave}
	case documents.DoubtPayment:
		o.Actions = []widgets.Action{action("wait", documents.Decision{Kind: documents.Wait}), leave}
		if len(line.PaidFrom) > 0 {
			o.More = append(o.More, widgets.MenuEntry{ID: "paid", Heading: true, Label: kit.Msg("web.documents.do.paid")})
		}
		for _, account := range line.PaidFrom {
			o.More = append(o.More, widgets.MenuEntry{ID: account.ID, Label: kit.Lit(account.Name), OnSelect: func() {
				r.answer(ctx, line, documents.Decision{Kind: documents.Paid, AccountID: account.ID})
			}})
		}
	default:
		o.Actions = []widgets.Action{action("other", documents.Decision{Kind: documents.Separate}), leave}
	}
	if len(now.Lines.Need) > 1 {
		o.Actions = append(o.Actions, widgets.Action{ID: "skip", Label: kit.Msg("web.documents.do.skip"), OnClick: func() { r.next(line.ID) }})
	}
}
