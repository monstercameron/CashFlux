// SPDX-License-Identifier: MIT

package design

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// fieldView draws one field without the form around it: in a line of a list inside a form, where
// a second form cannot be, and in a Worksheet, which has nothing to submit.
func fieldView(ctx context.Context, id string, field plainField, locked rx.Getter[bool]) h.Node {
	return checkedField(ctx, id, field, locked, func(*rx.Track) kit.Text { return kit.Text{} })
}

// checkedField is a fieldView that also shows what wrong returns.
func checkedField(ctx context.Context, id string, field plainField, locked rx.Getter[bool], wrong rx.Getter[kit.Text]) h.Node {
	draw := func(ctx context.Context) h.Node {
		b := widgets.FieldBinding{
			ID: id, Label: field.Label, Help: field.Help, Value: rx.New(""), Disabled: eitherOf(locked, field.Disabled), Ref: &h.ElRef{},
			Error: wrong, Set: func(string) {},
		}
		if field.Binding.Value != nil {
			b.Value, b.Set = field.Binding.Value, field.Binding.Set
			b.Error = func(t *rx.Track) kit.Text { return firstOf(kit.Lit(field.Binding.Error(t)), wrong(t)) }
		}
		if field.Render != nil {
			return field.Render(ctx, b)
		}
		return control(ctx, field.Field, b)
	}
	if field.Hidden == nil {
		return draw(ctx)
	}
	return h.If(func(t *rx.Track) bool { return !field.Hidden(t, nil) }, draw)
}

func control(ctx context.Context, field widgets.Field, b widgets.FieldBinding) h.Node {
	if isReading(ctx) {
		return h.T(labelOf(ctx, field.Options, b.Value.Peek()))
	}
	common, value := controlOf(b), mirror(ctx, b.Value)
	wrong, why := func(t *rx.Track) bool { return b.Error != nil && !b.Error(t).Zero() }, errorOf(ctx, b)
	switch field.Kind {
	case widgets.FieldSwitch:
		on := rx.New(false)
		rx.WatchSync(ctx, func(t *rx.Track) { on.Set(b.Value.Get(t) == switchedOn) })
		return kit.Switch(ctx, kit.SwitchOpts{Common: common, Label: b.Label, On: on, Invalid: wrong, Error: why, OnChange: func(on bool) { b.Set(writeSwitch(on)) }})
	case widgets.FieldRadio:
		return kit.RadioGroup(ctx, kit.RadioGroupOpts{Common: common, Legend: b.Label, Value: value, Options: field.Options, Required: field.Required, Invalid: wrong, Error: why, OnChange: b.Set})
	case widgets.FieldSelect:
		return kit.Select(ctx, kit.SelectOpts{Common: common, Label: b.Label, Value: value, Options: field.Options, Placeholder: field.Placeholder, Required: field.Required, Invalid: wrong, Error: why, OnChange: b.Set})
	case widgets.FieldDate:
		return kit.DateField(ctx, kit.DateFieldOpts{Common: common, Label: b.Label, Kind: kit.DateDay, Value: value, Required: field.Required, Invalid: wrong, Error: why, OnChange: b.Set})
	case widgets.FieldNumber:
		return kit.NumberField(ctx, kit.NumberFieldOpts{Common: common, Label: b.Label, RawValue: value, Min: field.Min, Max: field.Max, Step: field.Step, Required: field.Required, Invalid: wrong, Error: why, OnInput: b.Set})
	}
	kind := kit.TextKind(field.Kind)
	if field.Kind == "" || field.Kind == widgets.FieldText || field.Kind == widgets.FieldTextarea {
		kind = kit.KindText
	}
	return kit.TextField(ctx, kit.TextFieldOpts{Common: common, Label: b.Label, Value: value, Kind: kind, Multiline: field.Kind == widgets.FieldTextarea, Placeholder: field.Placeholder,
		Required: field.Required, MaxLength: field.MaxLength, Autocomplete: field.Autocomplete, Revealable: field.Kind == widgets.FieldPassword, Invalid: wrong, Error: why, OnInput: b.Set, OnChange: b.Set})
}

// eitherOf reports that one of the conditions there are is true.
func eitherOf(conditions ...rx.Getter[bool]) rx.Getter[bool] {
	return func(t *rx.Track) bool {
		met := false
		for _, condition := range conditions { // all of them, so that every one is followed
			met = condition != nil && condition(t) || met
		}
		return met
	}
}
