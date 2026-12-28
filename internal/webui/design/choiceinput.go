// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/stopgap"
)

// fewOptions is how many choices are shown side by side. More of them go into a list.
const fewOptions = 4

// SwitchInput returns a form field that is on or off.
func SwitchInput[T any](model *validate.TypedForm[T], field widgets.Field, get func(T) bool, set func(*T, bool)) widgets.FormField[T] {
	typed := validate.RegisterField(model, field.Name, rx.NewLens(get, set))
	field.Kind = widgets.FieldSwitch
	return widgets.FormField[T]{Field: field, Binding: widgets.BindTypedField(typed.StringAdapter(parseSwitch, writeSwitch))}
}

// A switch in a form has the value "true" or "".
const switchedOn = "true"

func parseSwitch(text string) (bool, error) { return text == switchedOn, nil }

func writeSwitch(on bool) string {
	if on {
		return switchedOn
	}
	return ""
}

// ChoiceInput returns a form field for one of a few known options: buttons to pick from up to four,
// else a list. Inside a Fold the first option counts as the usual one.
func ChoiceInput[T any](model *validate.TypedForm[T], field widgets.Field, get func(T) string, set func(*T, string), options []kit.Option) widgets.FormField[T] {
	return TextInput(model, choiceField(field, options), get, set)
}

// ChosenInput is ChoiceInput for a choice that always has a value. Its list does not offer "Choose one".
func ChosenInput[T any](model *validate.TypedForm[T], field widgets.Field, get func(T) string, set func(*T, string), options []kit.Option) widgets.FormField[T] {
	if len(options) <= fewOptions {
		return ChoiceInput(model, field, get, set, options)
	}
	field.Kind, field.Options = widgets.FieldSelect, options
	return TextInput(model, field, get, set)
}

func choiceField(field widgets.Field, options []kit.Option) widgets.Field {
	field.Kind, field.Options = widgets.FieldRadio, options
	grouped := slices.ContainsFunc(options, func(o kit.Option) bool { return !o.Group.Zero() })
	if len(options) <= fewOptions && !grouped {
		return field
	}
	field.Kind = widgets.FieldSelect
	none := slices.ContainsFunc(options, func(o kit.Option) bool { return o.Value == "" })
	if !none && field.Placeholder.Zero() {
		// Without it the list shows its first option although nothing is chosen.
		field.Placeholder = kit.Msg("web.form.choose")
	}
	return field
}

// WordOptions are choices whose words are in the copy: the key of each is the prefix and its value.
func WordOptions[V ~string](prefix string, values ...V) []kit.Option {
	out := make([]kit.Option, len(values))
	for i, value := range values {
		out[i] = kit.Option{Value: string(value), Label: kit.Msg(prefix + string(value))}
	}
	return out
}

// ListInput returns a form field for several of the options.
func ListInput[T any](model *validate.TypedForm[T], field widgets.Field, get func(T) []string, set func(*T, []string), options []kit.Option) widgets.FormField[T] {
	none := get(model.Peek())
	typed := validate.RegisterFieldEqual(model, field.Name, rx.NewLens(get, set), slices.Equal[[]string])
	field.Options = options
	field.Render = func(ctx context.Context, b widgets.FieldBinding) h.Node {
		if isReading(ctx) {
			return h.T(labelsOf(ctx, options, readList(b.Value.Peek())))
		}
		chosen := kit.NewList(readList(b.Value.Peek())...)
		rx.WatchSync(ctx, func(t *rx.Track) { chosen.Set(readList(b.Value.Get(t))) })
		choose := func(values []string) { b.Set(writeList(values)) }
		invalid := func(t *rx.Track) bool { return !b.Error(t).Zero() }
		why := errorOf(ctx, b)
		if len(options) <= fewOptions {
			return kit.CheckboxGroup(ctx, kit.CheckboxGroupOpts{
				Common: controlOf(b), Legend: b.Label, Values: chosen, Options: options, Required: field.Required,
				Invalid: invalid, Error: why, OnChange: choose,
			})
		}
		placeholder := field.Placeholder
		if placeholder.Zero() {
			placeholder = kit.Msg("web.form.pickMany")
		}
		return multiChoice(ctx, b, field, chosen, options, placeholder, invalid, why, choose)
	}
	return widgets.FormField[T]{Field: field, Binding: widgets.BindTypedField(typed.StringAdapter(func(text string) ([]string, error) {
		values := readList(text)
		if len(values) == 0 && len(none) == 0 {
			return none, nil // an empty list and none at all are the same record
		}
		return values, nil
	}, writeList))}
}

// multiChoice pairs a searchable Combobox with removable chips so picking works reliably on click
// and tap without covering Save. Works around kit.MultiSelect lacking a click-to-open trigger.
func multiChoice(ctx context.Context, b widgets.FieldBinding, field widgets.Field, chosen *rx.Signal[[]string],
	options []kit.Option, placeholder kit.Text, invalid rx.Getter[bool], why kit.Text, choose func([]string)) h.Node {
	picked, typed := rx.New(""), rx.New("")
	searching(ctx, typed)
	available := func(t *rx.Track) []kit.Option {
		selected := chosen.Get(t)
		var out []kit.Option
		for _, op := range options {
			if !slices.Contains(selected, op.Value) {
				out = append(out, op)
			}
		}
		return out
	}
	labelFor := func(t *rx.Track, value string) string {
		for _, op := range options {
			if op.Value == value {
				return op.Label.Getter(ctx)(t)
			}
		}
		return value
	}
	toggle := func(value string, add bool) {
		cur := slices.Clone(chosen.Peek())
		has := slices.Contains(cur, value)
		switch {
		case add && !has:
			cur = append(cur, value)
		case !add && has:
			cur = slices.DeleteFunc(cur, func(v string) bool { return v == value })
		default:
			return
		}
		chosen.Set(cur)
		choose(cur)
	}
	hasAny := func(t *rx.Track) bool { return len(chosen.Get(t)) > 0 }
	chips := h.If(hasAny, func(ctx context.Context) h.Node {
		return h.Div(filterRowStyle.Sheet(), h.ForSlice(chosen.Get, func(v string) string { return v }, func(a, b string) bool { return a == b },
			func(ctx context.Context, item rx.Read[string], _ rx.Read[int]) h.Node {
				v := item.Peek()
				return kit.Chip(ctx, kit.ChipOpts{
					Common:    kit.Common{Size: kit.SizeSm, Disabled: b.Disabled},
					Label:     kit.Fn(func(t *rx.Track) string { return labelFor(t, v) }),
					Removable: true,
					OnRemove:  func() { toggle(v, false) },
				})
			}))
	})
	common := controlOf(b)
	ref := b.Ref
	if ref == nil {
		ref = &h.ElRef{}
		common.Attrs = append(common.Attrs, h.Ref(ref))
	}
	common.Attrs = append(common.Attrs, h.Click(func() { stopgap.OpenCombobox(ref) }), h.OnBlur(func(h.Event) { typed.Set("") }))
	box := kit.Combobox(ctx, kit.ComboboxOpts{
		Common: common, Label: b.Label, Value: picked, OptionsFn: available, Placeholder: placeholder,
		Required: field.Required, Invalid: invalid, Error: why,
		OnInput: typed.Set,
		OnChange: func(value string) {
			typed.Set("")
			if value != "" {
				toggle(value, true)
				picked.Set("")
			}
		},
	})
	clear := h.If(hasAny, func(ctx context.Context) h.Node {
		return h.Div(Button(ctx, kit.ButtonOpts{
			Common:  kit.Common{Size: kit.SizeSm, Disabled: b.Disabled, Attrs: []h.Item{FlushStart()}},
			Label:   kit.Msg("web.form.clearAll"),
			Variant: kit.Ghost,
			OnClick: func() { chosen.Set(nil); choose([]string{}) },
		}))
	})
	return h.Div(amountsStyle.Sheet(), box, chips, clear)
}

// The form keeps every value as text. A list is written as JSON, because an option may contain any
// separator.
func readList(text string) []string {
	var values []string
	if text != "" && json.Unmarshal([]byte(text), &values) != nil {
		return nil
	}
	return values
}

func writeList(values []string) string {
	if len(values) == 0 {
		return ""
	}
	text, err := json.Marshal(values)
	if err != nil {
		return ""
	}
	return string(text)
}

func errorOf(ctx context.Context, b widgets.FieldBinding) kit.Text {
	return kit.Fn(func(t *rx.Track) string { return b.Error(t).Getter(ctx)(t) })
}
