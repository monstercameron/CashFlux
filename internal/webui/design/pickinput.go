// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/stopgap"
)

// restBeforeOptions is how long a record stays as it is before its options are asked for again.
const restBeforeOptions = 150 * time.Millisecond

// PickOption changes how PickInput works.
type PickOption int

// Free lets typed words stand that are not among the options, such as the name of a new bank.
const Free PickOption = iota

// PickInput returns a form field for one of many options, found by typing a part of its name. Leaving
// the field takes the option when the typed words fit exactly one. When they fit none or several they
// stay, the field says so, and the form is not saved until somebody has chosen.
//
// The options may depend on the rest of the form: they are asked for again once the record has stopped
// changing. That is before the person gets to the field, because new options draw it anew, and a
// press that has begun would be lost. A choice that is no longer among them stays until the person
// picks another one or the kernel refuses it.
func PickInput[T any](model *validate.TypedForm[T], field widgets.Field, get func(T) string, set func(*T, string), options func(context.Context, T) ([]kit.Option, error), how ...PickOption) widgets.FormField[T] {
	also, free := field.Validate, slices.Contains(how, Free)
	field.Validate = func(text string, values func(string) string) kit.Text {
		if _, wrong := unfitting(text); !wrong.Zero() || also == nil {
			return wrong
		}
		return also(text, values)
	}
	field.Render = func(ctx context.Context, b widgets.FieldBinding) h.Node {
		if isReading(ctx) {
			return pickedText(ctx, b.Value.Peek(), func(ctx context.Context) ([]kit.Option, error) { return options(ctx, model.Peek()) })
		}
		found := reoffered(ctx, func(ctx context.Context) ([]kit.Option, error) { return options(ctx, model.Peek()) })
		again := rx.Debounce(ctx, restBeforeOptions, found.Refetch)
		var selfDepth int
		first := true
		rx.WatchSync(ctx, func(t *rx.Track) {
			model.Value(t)
			if first {
				first = false
				return
			}
			if selfDepth > 0 {
				return
			}
			again()
		})
		p := newPicker(ctx, field.Name, b, found, free, &selfDepth)
		common := controlOf(b)
		ref := b.Ref
		if ref == nil {
			ref = &h.ElRef{}
			common.Attrs = append(common.Attrs, h.Ref(ref))
		}
		common.Attrs = append(common.Attrs, h.Click(func() { stopgap.OpenCombobox(ref) }), h.OnBlur(func(h.Event) { p.leave() }), h.OnKeyDown(func(e h.Event) {
			if e.Key() == "Escape" {
				p.forget()
			}
		}))
		return kit.Combobox(ctx, kit.ComboboxOpts{
			Common: common, Label: b.Label, Placeholder: firstOf(field.Placeholder, kit.Msg("web.form.pick")),
			// It hands over every text. What does not fit is for the picker to say, because the widget
			// would empty the field without a word.
			Required: field.Required, AllowCustom: true, Value: p.shown,
			OnInput: p.input, OnChange: func(value string) { p.take(value); p.forget() },
			OptionsFn: p.fits, Filter: true,
			Loading:       func(t *rx.Track) bool { _, loaded := found.Data(t); return !loaded && found.Err(t) == nil },
			LoadError:     func(t *rx.Track) bool { return found.Err(t) != nil },
			LoadErrorText: kit.Msg("web.load.failed"), NoResults: p.noResults(ctx),
			Invalid: func(t *rx.Track) bool { return !p.problem(t).Zero() },
			Error:   kit.Fn(func(t *rx.Track) string { return p.problem(t).Getter(ctx)(t) }),
		})
	}
	typed := validate.RegisterField(model, field.Name, rx.NewLens(get, set))
	return widgets.FormField[T]{Field: field, Binding: widgets.BindTypedField(typed.StringAdapter(func(text string) (string, error) {
		if _, wrong := unfitting(text); !wrong.Zero() {
			return "", errUnread
		}
		return text, nil
	}, func(value string) string { return value }))}
}

// Words that fit none or several options are kept in the form behind one of these, which nobody can
// type, so that they are never taken for a choice.
const (
	fitsNone    = "\x00none "
	fitsSeveral = "\x00several "
)

// unfitting returns the words behind such a mark, and what is wrong with them.
func unfitting(value string) (string, kit.Text) {
	if words, is := strings.CutPrefix(value, fitsNone); is {
		return words, kit.Msg("web.form.noFit", i18n.Str("text", words))
	}
	if words, is := strings.CutPrefix(value, fitsSeveral); is {
		return words, kit.Msg("web.form.manyFit", i18n.Str("text", words))
	}
	return "", kit.Text{}
}

// picker is what stands between a field of a form and the control that finds an option.
type picker struct {
	ctx       context.Context
	b         widgets.FieldBinding
	found     *rx.Resource[[]kit.Option]
	free      bool
	selfDepth *int
	// typed are the words since the last choice. The widget would search for the name of the present
	// choice as soon as its list opens, and offer nothing else. So the search is done here.
	typed *rx.Signal[string]
	fits  rx.Getter[[]kit.Option]
	// shown is the value of the control: an option it knows, or the words that fit none.
	shown *rx.Signal[string]
	wrong *rx.Signal[kit.Text]
}

func newPicker(ctx context.Context, name string, b widgets.FieldBinding, found *rx.Resource[[]kit.Option], free bool, selfDepth *int) *picker {
	p := &picker{ctx: ctx, b: b, found: found, free: free, selfDepth: selfDepth, typed: rx.New(""), shown: rx.New(""), wrong: rx.NewEqual(kit.Text{}, nil)}
	p.fits = matching(ctx, found, p.typed)
	searching(ctx, p.typed)
	known := ""
	seenIDs := Remembered(ctx, "pick-seen-"+name, func() map[string]bool { return map[string]bool{} })
	rx.WatchSync(ctx, func(t *rx.Track) {
		all, ok := found.Data(t)
		if ok {
			for _, o := range all {
				if o.Value != "" && o.Value != o.Label.Resolve(ctx) {
					seenIDs[o.Value] = true
				}
			}
		}
		value := b.Value.Get(t)
		words, wrong := unfitting(value)
		p.wrong.Set(wrong)
		switch {
		case !wrong.Zero():
			p.shown.Set(words)
		case free && ok && value != "" && seenIDs[value] && !slices.ContainsFunc(all, func(o kit.Option) bool { return o.Value == value }):
			p.shown.Set("")
			p.wrong.Set(kit.Msg("web.form.choiceGone"))
		case free || value == known || slices.ContainsFunc(p.fits(t), func(o kit.Option) bool { return o.Value == value }):
			known = value
			p.shown.Set(value)
		default:
			p.shown.Set("") // the id of a record says nothing to anybody
		}
	})
	rx.WatchSync(ctx, func(t *rx.Track) {
		found.Data(t)
		// Words that fitted none may fit one of the new options.
		if words, wrong := unfitting(b.Value.Peek()); !wrong.Zero() {
			p.take(words)
		}
	})
	return p
}

func (p *picker) forget() { p.typed.Set("") }

// leave says again what is wrong with words that were changed and changed back.
func (p *picker) leave() {
	p.forget()
	_, wrong := unfitting(p.b.Value.Peek())
	p.wrong.Set(wrong)
}

func (p *picker) problem(t *rx.Track) kit.Text { return firstOf(p.wrong.Get(t), p.b.Error(t)) }

func (p *picker) noResults(ctx context.Context) kit.Text {
	if !p.free {
		return kit.Msg("web.form.noMatch")
	}
	language := Tongue(ctx)
	return kit.Fn(func(t *rx.Track) string {
		language(t)
		if text := strings.TrimSpace(p.typed.Get(t)); text != "" {
			return i18n.T(ctx, "web.form.newChoice", i18n.Str("text", text))
		}
		return i18n.T(ctx, "web.form.noMatch")
	})
}

func (p *picker) setValue(value string) {
	if p.selfDepth != nil {
		*p.selfDepth++
		defer func() { *p.selfDepth-- }()
	}
	p.b.Set(value)
}

// input hears of every letter.
func (p *picker) input(text string) {
	p.typed.Set(text)
	p.wrong.Set(kit.Text{})
	if p.free {
		p.setValue(text)
		return
	}
	// The control knows nothing of a choice that is gone, so it does not say when it is taken away.
	if text == "" && p.shown.Peek() == "" && p.b.Value.Peek() != "" {
		p.setValue("")
	}
}

// take puts a choice into the form, or typed words that fit exactly one option.
func (p *picker) take(value string) {
	all, _ := p.found.Data(rx.Untracked())
	if value == "" || p.free || slices.ContainsFunc(all, func(o kit.Option) bool { return o.Value == value }) {
		p.setValue(value)
		return
	}
	fits := slices.DeleteFunc(fitting(p.ctx, all, value), func(o kit.Option) bool { return o.Disabled })
	switch len(fits) {
	case 0:
		p.setValue(fitsNone + value)
	case 1:
		p.shown.Set(fits[0].Value)
		p.setValue(fits[0].Value)
	default:
		p.setValue(fitsSeveral + value)
	}
}

// fitting are the options whose name or group contains the words.
func fitting(ctx context.Context, all []kit.Option, words string) []kit.Option {
	words = strings.ToLower(strings.TrimSpace(words))
	var fits []kit.Option
	for _, option := range all {
		if strings.Contains(strings.ToLower(option.Group.Resolve(ctx)+" "+option.Label.Resolve(ctx)), words) {
			fits = append(fits, option)
		}
	}
	return fits
}

// matching returns the options whose name or group contains what was typed. It passes them on only
// when they are different ones, so that a list somebody has open is not drawn again for nothing.
func matching(ctx context.Context, found *rx.Resource[[]kit.Option], typed *rx.Signal[string]) rx.Getter[[]kit.Option] {
	same := func(a, b kit.Option) bool {
		return a.Value == b.Value && a.Disabled == b.Disabled &&
			a.Label.Resolve(ctx) == b.Label.Resolve(ctx) && a.Group.Resolve(ctx) == b.Group.Resolve(ctx)
	}
	out := rx.NewEqual([]kit.Option(nil), func(a, b []kit.Option) bool { return slices.EqualFunc(a, b, same) })
	rx.WatchSync(ctx, func(t *rx.Track) {
		all, _ := found.Data(t)
		out.Set(fitting(ctx, all, typed.Get(t)))
	})
	return out.Get
}
