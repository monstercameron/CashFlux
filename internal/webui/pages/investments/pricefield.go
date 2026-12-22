// SPDX-License-Identifier: MIT

package investments

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// priceField is the number field of the forms on its own, for a line that saves by itself.
type priceField struct {
	model *validate.TypedForm[typedPrice]
	field widgets.FormField[typedPrice]
	text  *rx.Signal[string]
	why   *rx.Signal[kit.Text]
	ref   h.ElRef
}

type typedPrice struct{ units *int64 }

func newPriceField(ctx context.Context) *priceField {
	f := &priceField{text: rx.New(""), why: rx.NewEqual(kit.Text{}, nil)}
	f.model = validate.NewTypedFormEqual(ctx, typedPrice{}, func(a, b typedPrice) bool {
		return a.units == b.units || a.units != nil && b.units != nil && *a.units == *b.units
	})
	f.field = design.DecimalInput(f.model, widgets.Field{Name: "price"}, func(v typedPrice) *int64 { return v.units },
		func(v *typedPrice, units *int64) { v.units = units }, investments.DecimalPlaces)
	return f
}

// draw shows the field. help is the quiet line below it.
func (f *priceField) draw(ctx context.Context, id string, label, help kit.Text, disabled rx.Getter[bool]) h.Node {
	return f.field.Render(ctx, widgets.FieldBinding{
		ID: id, Label: label, Help: help, Value: f.text, Disabled: disabled, Error: f.why.Get, Ref: &f.ref, Set: f.set,
	})
}

func (f *priceField) set(text string) {
	f.text.Set(text)
	f.why.Set(kit.Text{})
	f.field.Binding.Set(text)
}

// empty reports that nothing is typed.
func (f *priceField) empty(t *rx.Track) bool { return f.text.Get(t) == "" }

// read returns the number, or nil for an empty field. It says what is wrong with the rest.
func (f *priceField) read() (units *investments.Decimal, ok bool) {
	why := f.field.Validate(f.text.Peek(), func(string) string { return "" })
	f.why.Set(why)
	if !why.Zero() || f.text.Peek() == "" {
		return nil, why.Zero()
	}
	return new(typed(f.model.Peek().units)), true
}
