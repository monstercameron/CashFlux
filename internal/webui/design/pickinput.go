// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// restBeforeOptions is how long a record stays as it is before its options are asked for again.
const restBeforeOptions = 150 * time.Millisecond

// PickOption changes how PickInput works.
type PickOption int

// Free lets typed words stand that are not among the options, such as the name of a new bank.
const Free PickOption = iota

// PickInput returns a form field for one of many options, found by typing a part of its name. The
// options may depend on the rest of the form: they are asked for again once the record has stopped
// changing. That is before the person gets to the field, because new options draw it anew, and a
// press that has begun would be lost. A choice that is no longer among them stays until the person
// picks another one or the kernel refuses it.
func PickInput[T any](model *validate.TypedForm[T], field widgets.Field, get func(T) string, set func(*T, string), options func(context.Context, T) ([]kit.Option, error), how ...PickOption) widgets.FormField[T] {
	field.Render = func(ctx context.Context, b widgets.FieldBinding) h.Node {
		if isReading(ctx) {
			return pickedText(ctx, b.Value.Peek(), func(ctx context.Context) ([]kit.Option, error) { return options(ctx, model.Peek()) })
		}
		found := rx.NewResource(ctx, func(ctx context.Context) ([]kit.Option, error) {
			return options(ctx, model.Peek())
		}, rx.WithKeepPrevious[[]kit.Option]())
		again := rx.Debounce(ctx, restBeforeOptions, found.Refetch)
		chosen := get(model.Peek())
		rx.WatchSync(ctx, func(t *rx.Track) {
			if now := get(model.Value(t)); now != chosen {
				chosen = now // the choice itself changes nothing about what there is to choose
				return
			}
			again()
		})
		// The widget would search for the name of the present choice as soon as its list opens, and
		// offer nothing else. So the search is done here, and only for what the person typed.
		typed := rx.New("")
		forget := func() { typed.Set("") }
		common := controlOf(b)
		common.Attrs = append(common.Attrs, h.OnBlur(func(h.Event) { forget() }), h.OnKeyDown(func(e h.Event) {
			if e.Key() == "Escape" {
				forget()
			}
		}))
		return kit.Combobox(ctx, kit.ComboboxOpts{
			Common: common, Label: b.Label, Placeholder: firstOf(field.Placeholder, kit.Msg("web.form.pick")),
			Required: field.Required, AllowCustom: slices.Contains(how, Free), Value: mirror(ctx, b.Value),
			OnInput: typed.Set, OnChange: func(value string) { b.Set(value); forget() },
			OptionsFn: matching(ctx, found, typed), Filter: true,
			Loading:       func(t *rx.Track) bool { _, loaded := found.Data(t); return !loaded && found.Err(t) == nil },
			LoadError:     func(t *rx.Track) bool { return found.Err(t) != nil },
			LoadErrorText: kit.Msg("web.load.failed"), NoResults: kit.Msg("web.form.noMatch"),
			Invalid: func(t *rx.Track) bool { return !b.Error(t).Zero() }, Error: errorOf(ctx, b),
		})
	}
	return TextInput(model, field, get, set)
}

// matching returns the options whose name or group contains what was typed. It passes them on only
// when they are different ones, so that a list somebody has open is not drawn again for nothing. The
// first ones wait until the field is on the page, because the widget does not take new options from
// another goroutine while it is being built (GoWebFrameWidgets#258).
func matching(ctx context.Context, found *rx.Resource[[]kit.Option], typed *rx.Signal[string]) rx.Getter[[]kit.Option] {
	same := func(a, b kit.Option) bool {
		return a.Value == b.Value && a.Disabled == b.Disabled &&
			a.Label.Resolve(ctx) == b.Label.Resolve(ctx) && a.Group.Resolve(ctx) == b.Group.Resolve(ctx)
	}
	out := rx.NewEqual([]kit.Option(nil), func(a, b []kit.Option) bool { return slices.EqualFunc(a, b, same) })
	drawn := rx.New(false)
	rx.AfterCommit(ctx, func() { drawn.Set(true) })
	rx.WatchSync(ctx, func(t *rx.Track) {
		if !drawn.Get(t) {
			return
		}
		all, _ := found.Data(t)
		wanted := strings.ToLower(strings.TrimSpace(typed.Get(t)))
		var fits []kit.Option
		for _, option := range all {
			if strings.Contains(strings.ToLower(option.Group.Resolve(ctx)+" "+option.Label.Resolve(ctx)), wanted) {
				fits = append(fits, option)
			}
		}
		out.Set(fits)
	})
	return out.Get
}
