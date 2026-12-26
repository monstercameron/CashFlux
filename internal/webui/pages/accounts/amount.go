// SPDX-License-Identifier: MIT

package accounts

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// typed is an amount somebody types.
type typed struct{ amount *money.Money }

// amountField is one amount outside a form, for a list in which every line saves by itself. It reads
// amounts the way the forms do.
type amountField struct {
	model *validate.TypedForm[typed]
	field widgets.FormField[typed]
	text  *rx.Signal[string]
	why   *rx.Signal[kit.Text]
	ref   h.ElRef
}

func newAmountField(ctx context.Context, start *money.Money, currency string) *amountField {
	f := &amountField{model: validate.NewTypedFormEqual(ctx, typed{start}, sameAmount), why: rx.NewEqual(kit.Text{}, nil)}
	f.field = design.AmountInput(f.model, widgets.Field{Name: "balance"}, func(v typed) *money.Money { return v.amount },
		func(v *typed, amount *money.Money) { v.amount = amount }, func(typed) string { return currency })
	f.text = rx.New(f.field.Binding.Value.Peek())
	return f
}

func sameAmount(a, b typed) bool {
	return a.amount == b.amount || a.amount != nil && b.amount != nil && *a.amount == *b.amount
}

// draw shows the field. help is the quiet line below it.
func (f *amountField) draw(ctx context.Context, id string, label, help kit.Text, disabled rx.Getter[bool]) h.Node {
	return f.field.Render(ctx, widgets.FieldBinding{
		ID: id, Label: label, Help: help, Value: f.text, Disabled: disabled, Error: f.why.Get, Ref: &f.ref, Set: f.set,
	})
}

func (f *amountField) set(text string) {
	f.text.Set(text)
	f.why.Set(kit.Text{})
	f.field.Binding.Set(text)
}

// empty reports that nothing is typed.
func (f *amountField) empty(t *rx.Track) bool { return f.text.Get(t) == "" }

// read returns the amount, or nil for an empty field. It says what is wrong with the rest.
func (f *amountField) read() (amount *money.Money, ok bool) {
	why := f.field.Validate(f.text.Peek(), func(string) string { return "" })
	f.why.Set(why)
	if !why.Zero() || f.text.Peek() == "" {
		return nil, why.Zero()
	}
	return f.model.Peek().amount, true
}

// negOf returns the additive inverse of m using checked negation.
func negOf(m money.Money) money.Money {
	neg, err := m.NegChecked()
	if err != nil {
		return m
	}
	return neg
}
