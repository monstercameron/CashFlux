// SPDX-License-Identifier: MIT

package documents

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// form changes a line or adds one. Leaving a line out is its way to go away.
func (r *review) form(ctx context.Context, now documents.Review, line documents.Line, close func()) h.Node {
	charged := line.Amount
	if charged != nil && charged.Currency != now.Currency {
		charged = nil // The file does not say what it was in the currency of the account, so nothing is proposed.
	}
	o := design.EditorOpts[documents.LineEdit]{
		Initial: documents.LineEdit{ID: line.ID, Day: line.Day, Text: line.Text, Amount: charged, CategoryID: line.CategoryID, FromAccountID: line.FromAccountID, AsIncome: asIncome(now, line)}, Stored: true,
		Fields: func(model *validate.TypedForm[documents.LineEdit]) []widgets.FormField[documents.LineEdit] {
			return fields(model, now)
		},
		Close: close, SaveLabel: kit.Msg("web.documents.form.save"), Saved: kit.Msg("web.documents.did.save"),
		Save: func(ctx context.Context, edit documents.LineEdit) (kernel.Receipt, error) {
			defer r.refresh()
			return r.area.EditLine(ctx, r.id, edit)
		},
	}
	if line.State != "" {
		o.RemoveLabel, o.Removed = kit.Msg("web.documents.do.leave"), kit.Msg("web.documents.did.leftOut")
		o.Remove = func(ctx context.Context) (kernel.Receipt, error) {
			defer r.refresh()
			return r.area.Decide(ctx, r.id, documents.Decision{Kind: documents.Leave}, line.ID)
		}
	}
	if line.Problem == "" {
		return design.Editor(ctx, o)
	}
	// What the file says stays in sight while somebody corrects it.
	return stack(ctx, "", func(context.Context) h.Node { return h.P(h.T(line.Raw)) }, func(ctx context.Context) h.Node { return design.Editor(ctx, o) })
}

func fields(model *validate.TypedForm[documents.LineEdit], now documents.Review) []widgets.FormField[documents.LineEdit] {
	pick := func(name string, from []documents.Choice, get func(documents.LineEdit) string, set func(*documents.LineEdit, string)) widgets.FormField[documents.LineEdit] {
		return design.PickInput(model, widgets.Field{Name: name, Label: kit.Msg("web.documents.form." + name)}, get, set,
			func(context.Context, documents.LineEdit) ([]kit.Option, error) { return choices(from), nil })
	}
	out := []widgets.FormField[documents.LineEdit]{
		design.DayInput(model, widgets.Field{Name: "day", Label: kit.Msg("web.documents.form.day"), Required: true},
			func(e documents.LineEdit) time.Time { return e.Day }, func(e *documents.LineEdit, v time.Time) { e.Day = v }),
		design.TextInput(model, widgets.Field{Name: "text", Label: kit.Msg("web.documents.form.text"), Required: true},
			func(e documents.LineEdit) string { return e.Text }, func(e *documents.LineEdit, v string) { e.Text = v }),
		design.AmountInput(model, widgets.Field{Name: "amount", Label: kit.Msg("web.documents.form.amount"), Help: kit.Msg("web.documents.form.amountHelp"), Required: true},
			func(e documents.LineEdit) *money.Money { return e.Amount }, func(e *documents.LineEdit, v *money.Money) { e.Amount = v }, currencyOf[documents.LineEdit](now)),
		pick("category", now.Categories, func(e documents.LineEdit) string { return e.CategoryID }, func(e *documents.LineEdit, v string) {
			e.CategoryID, e.AsIncome = v, false // what somebody said about the category before
		}),
		design.SwitchInput(model, widgets.Field{
			Name: "moneyBack", Label: kit.Msg("web.documents.form.moneyBack"), Help: kit.Msg("web.documents.form.moneyBackHelp"),
			Hidden: func(t *rx.Track, _ func(string) string) bool { return !now.MoneyBack(model.Value(t)) },
		}, func(e documents.LineEdit) bool { return !e.AsIncome }, func(e *documents.LineEdit, v bool) { e.AsIncome = !v }),
	}
	if now.Sums.Owed { // only a debt is paid from another account
		out = append(out, pick("from", now.OtherAccounts, func(e documents.LineEdit) string { return e.FromAccountID }, func(e *documents.LineEdit, v string) { e.FromAccountID = v }))
	}
	return out
}

// asIncome reports whether somebody said that a line is income although its category is for spending.
func asIncome(now documents.Review, line documents.Line) bool {
	return !line.MoneyBack && now.MoneyBack(documents.LineEdit{Amount: line.Amount, CategoryID: line.CategoryID, FromAccountID: line.FromAccountID})
}

func currencyOf[T any](now documents.Review) func(T) string {
	return func(T) string { return now.Currency }
}

// balances are what a statement says about its account.
type balances struct{ start, end *money.Money }

// statement is the form with the balances a statement gives.
func (r *review) statement(ctx context.Context, now documents.Review, close func()) h.Node {
	initial := balances{}
	if now.Check != nil {
		initial = balances{now.Check.Start, now.Check.End}
	}
	return design.Editor(ctx, design.EditorOpts[balances]{
		Initial: initial, Stored: now.Check != nil, Close: close, SaveLabel: kit.Msg("web.documents.check.save"), Saved: kit.Msg("web.documents.did.answer"),
		Fields: func(model *validate.TypedForm[balances]) []widgets.FormField[balances] {
			return []widgets.FormField[balances]{
				design.AmountInput(model, widgets.Field{Name: "start", Label: kit.Msg("web.documents.check.start")},
					func(b balances) *money.Money { return b.start }, func(b *balances, v *money.Money) { b.start = v }, currencyOf[balances](now)),
				design.AmountInput(model, widgets.Field{Name: "end", Label: kit.Msg("web.documents.check.end")},
					func(b balances) *money.Money { return b.end }, func(b *balances, v *money.Money) { b.end = v }, currencyOf[balances](now)),
			}
		},
		Save: func(ctx context.Context, b balances) (kernel.Receipt, error) {
			defer r.refresh()
			return r.area.SetStatement(ctx, r.id, b.start, b.end)
		},
	})
}
