// SPDX-License-Identifier: MIT

package goals

import (
	"context"
	"net/url"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// asking lists the goals that look like a debt nobody has linked them to. Somebody who may only look
// could not answer, and is not asked.
func (s sheet) asking() []goals.Row {
	if !s.CanEdit {
		return nil
	}
	var out []goals.Row
	for _, group := range s.Groups {
		for _, row := range group.Rows {
			if row.Asks != nil {
				out = append(out, row)
			}
		}
	}
	return out
}

// questions asks for each of those goals whether it pays the debt off. It stands under the picture,
// because most of the goals are in there and have no row.
func (p *page) questions(ctx context.Context, s rx.Getter[sheet]) h.Node {
	return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.goals.asks"), Plain: true, Rows: func(t *rx.Track) []design.Row {
		rows := s(t).asking()
		out := make([]design.Row, len(rows))
		for i, row := range rows {
			out[i] = design.Row{ID: "asks-" + row.ID, Title: row.Name, Href: panel{verb: design.OpenKey, id: row.ID}.href(),
				Detail: i18n.T(ctx, "web.goals.asks.this", with("debt", row.Asks.Name)), Actions: p.yesOrNo(ctx, row)}
		}
		return out
	}})
}

// question asks the same in the drawer of the goal, and says what a yes does.
func (p *page) question(ctx context.Context, now rx.Getter[goals.Goal]) h.Node {
	return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.goals.asks"), Plain: true, Rows: func(t *rx.Track) []design.Row {
		g := now(t)
		if g.Asks == nil {
			return nil // answered, while the drawer still has the question
		}
		key := "web.goals.asks.then"
		if len(g.Places) > 0 {
			key = "web.goals.asks.frees"
		}
		return []design.Row{{ID: "asks", Title: i18n.T(ctx, "web.goals.asks.this", with("debt", g.Asks.Name)), Detail: i18n.T(ctx, key), Actions: p.yesOrNo(ctx, g.Row)}}
	}})
}

// yesOrNo are the two answers. Their names for screen readers say what they are about, because several
// goals can ask at once.
func (p *page) yesOrNo(ctx context.Context, row goals.Row) []widgets.Action {
	about := []i18n.Arg{with("goal", row.Name), with("debt", row.Asks.Name)}
	answer := func(id string, yes bool) widgets.Action {
		key := "web.goals.asks." + id
		return widgets.Action{ID: id, Label: kit.Msg(key), Variant: kit.Ghost, Attrs: []h.Item{h.Aria("label", i18n.T(ctx, key+".full", about...))}, OnClick: func() {
			p.freeing(ctx, func(ctx context.Context) (goals.Freed, error) {
				return p.area.AnswerDebt(ctx, row.ID, row.Asks.AccountID, yes)
			}, key+".done", nil, about...)
		}}
	}
	yes := answer("yes", true)
	yes.Variant = kit.Outline
	return []widgets.Action{yes, answer("no", false)}
}

// freeing runs a change that can make money free again, and says how much that was.
func (p *page) freeing(ctx context.Context, do func(context.Context) (goals.Freed, error), said string, then func(kernel.Receipt), words ...i18n.Arg) {
	freed := rx.NewEqual[*kernel.Total](nil, nil)
	p.do.Run(design.RunOpts{
		Do: func(ctx context.Context) (kernel.Receipt, error) {
			out, err := do(ctx)
			freed.Set(out.Amount)
			return out.Receipt, err
		},
		Done: kit.Fn(func(t *rx.Track) string {
			if total := freed.Get(t); total != nil {
				return i18n.T(ctx, said+".freed", append(words[:len(words):len(words)], with("amount", design.AmountText(total.Amount)))...)
			}
			return i18n.T(ctx, said, words...)
		}),
		Then: then,
	})
}

// already says what the bills bring to the debt of a goal each month. The month's part of the goal and the
// amounts that are tried count that in, so without it "$0 a month" would seem to pay the debt off.
func already(row goals.Row) []design.Sentence {
	if row.Pays == nil || row.Bills == nil {
		return nil
	}
	return []design.Sentence{design.Say("web.goals.open.already", amountPart("bills", row.Bills), design.Word("debt", row.Pays.Name))}
}

// billsAlone reports that only bills are known to pay for a goal, and that they get it to its end.
func billsAlone(row goals.Row) bool {
	return row.Pays != nil && row.Bills != nil && row.Monthly == nil && !row.Finish.IsZero()
}

// byBills is already for the drawer of a goal. When nothing else is planned for the goal, it also says in
// which month the bills have paid the debt off.
func byBills(row goals.Row) []design.Sentence {
	if !billsAlone(row) {
		return already(row)
	}
	return []design.Sentence{design.Say("web.goals.open.bills", amountPart("bills", row.Bills), design.Word("debt", row.Pays.Name), design.Word("month", monthOf(row.Finish)))}
}

// owed is the debt that a goal pays off, with the way there.
func owed(ctx context.Context, now rx.Getter[goals.Goal]) h.Node {
	return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.goals.debt"), Plain: true, Rows: func(t *rx.Track) []design.Row {
		debt := now(t).Pays
		if debt == nil {
			return nil
		}
		return []design.Row{{
			ID: debt.AccountID, Title: debt.Name, Href: linkTo("/accounts", design.OpenKey, debt.AccountID), Detail: i18n.T(ctx, "web.goals.debt.how"),
			Reading: i18n.T(ctx, "web.goals.debt.owed", with("amount", design.AmountText(debt.Owed))),
		}}
	}})
}

// payHref is the form of Accounts that records a payment to a debt.
func payHref(accountID string) string {
	return "/accounts?" + url.Values{design.OpenKey: {"transfer"}, "to": {accountID}}.Encode()
}

// wording picks the words for a goal that pays off a debt, or those for any other.
func wording(ctx context.Context, now rx.Getter[goals.Goal], key string) kit.Text {
	return kit.Fn(func(t *rx.Track) string {
		if now(t).Pays != nil {
			return i18n.T(ctx, key+".debt")
		}
		return i18n.T(ctx, key)
	})
}

// kept says why nothing is set aside for a goal of the month: because of a debt.
func kept(rows []goals.Proposed) []design.Sentence {
	var out []design.Sentence
	say := func(key string, row goals.Proposed, debt *goals.Debt) {
		if debt != nil {
			out = append(out, design.Say("web.goals.month."+key, design.Word("goal", row.Goal), design.Word("debt", debt.Name)))
		}
	}
	for _, row := range rows {
		say("pays", row, row.Pays)
		say("asks", row, row.Asks)
	}
	return out
}

// because says so under the amounts of the month.
func because(why []design.Sentence) func(context.Context, monthDraft) ([]design.Sentence, error) {
	if len(why) == 0 {
		return nil
	}
	return func(context.Context, monthDraft) ([]design.Sentence, error) { return why, nil }
}

// ofDebt reports that a row is about a debt, so that nothing is set aside there.
func ofDebt(row goals.Proposed) bool { return row.Pays != nil || row.Asks != nil }

// places are where the money of a goal can go: into an account, or to a debt that it pays off.
func (f goalForm) places() []kit.Option {
	out := choiceOptions(f.Accounts, kit.Option{Label: kit.Msg("web.goals.form.anyAccount")})
	for _, debt := range f.Debts {
		out = append(out, kit.Option{Value: debt.ID, Label: kit.Msg("web.goals.form.pays", with("debt", debt.Name))})
	}
	return out
}
