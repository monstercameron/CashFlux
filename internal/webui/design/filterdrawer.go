// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"net/url"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// drawer holds the filters, the saved views and, on phones, the search.
func (f *filters) drawer(ctx context.Context, _ string, close func()) h.Node {
	items := []h.Item{openingStyle.Sheet()}
	if f.folded(rx.Untracked()) {
		items = append(items, f.searchField(ctx, kit.Common{ID: "filter-search"}))
	}
	for _, filter := range f.Filters {
		items = append(items, h.If(func(t *rx.Track) bool { return f.offers(t, filter) }, func(ctx context.Context) h.Node { return f.choice(ctx, filter) }))
	}
	if f.Views != nil {
		items = append(items, f.views(ctx))
	}
	fallback := i18n.BindT(ctx, "web.picture.stop.done")
	badAmount := func(t *rx.Track) bool { return f.badAmounts != nil && f.badAmounts.Get(t) }
	doneLabel := func(t *rx.Track) string {
		if badAmount(t) {
			return fallback(t)
		}
		if f.Matches != nil {
			if text := f.Matches(t); text != "" {
				return text
			}
		}
		return fallback(t)
	}
	return h.Div(append(items, Button(ctx, kit.ButtonOpts{
		Common: kit.Common{ID: "filters-done", Disabled: badAmount}, Label: kit.Fn(doneLabel), Block: true, OnClick: close,
	}))...)
}

// offers reports that there is something to choose. "Any" alone is no choice, but a filter that is on
// stays, so that it can be taken off here too.
func (f *filters) offers(t *rx.Track, filter Filter) bool {
	if filter.Range != nil || f.rc.Query(t, filter.ID) != "" {
		return true
	}
	least := 2
	if filter.Several {
		least = 1
	}
	return len(filter.Options(t)) >= least
}

func (f *filters) choice(ctx context.Context, filter Filter) h.Node {
	switch {
	case filter.Range != nil:
		return f.amounts(ctx, filter)
	case filter.Several:
		return f.several(ctx, filter)
	}
	usual := func(t *rx.Track) string {
		if options := filter.Options(t); len(options) > 0 {
			return options[0].Value
		}
		return ""
	}
	chosen := rx.New("")
	rx.WatchSync(ctx, func(t *rx.Track) {
		value := f.rc.Query(t, filter.ID)
		if filter.HideChip != nil && filter.HideChip(t) {
			// When another word in the address overrides this filter, the filter appends an entry for it.
			if options := filter.Options(t); len(options) > 0 {
				value = options[len(options)-1].Value
			}
		} else if value == "" {
			value = usual(t)
		}
		chosen.Set(value)
	})
	return kit.Select(ctx, kit.SelectOpts{
		Common: kit.Common{ID: "filter-" + filter.ID}, Label: filter.Label, Value: chosen, OptionsFn: filter.Options,
		OnChange: func(value string) {
			if filter.HideChip != nil && filter.HideChip(rx.Untracked()) {
				if options := filter.Options(rx.Untracked()); len(options) > 0 && value == options[len(options)-1].Value {
					return
				}
			}
			if value == usual(rx.Untracked()) {
				value = ""
			}
			if len(filter.Clears) == 0 {
				SetWord(f.rc, filter.ID, value)
				return
			}
			rewrite(f.rc, func(words url.Values) {
				if value == "" {
					words.Del(filter.ID)
				} else {
					words.Set(filter.ID, value)
				}
				for _, key := range filter.Clears {
					words.Del(key)
				}
			})
		},
	})
}

// views chooses a saved view, forgets the one in use, or saves the filters that are on.
func (f *filters) views(ctx context.Context) h.Node {
	v := f.Views
	active := func(t *rx.Track) bool { return v.Active(t) != "" }
	unsaved := func(t *rx.Track) bool {
		return !active(t) && (len(f.on(ctx, t)) > 0 || f.rc.Query(t, SearchKey) != "")
	}
	return h.Fragment(
		h.If(func(t *rx.Track) bool { return len(v.Names(t)) > 0 }, func(ctx context.Context) h.Node {
			chosen := rx.New("")
			rx.WatchSync(ctx, func(t *rx.Track) { chosen.Set(v.Active(t)) })
			return kit.Select(ctx, kit.SelectOpts{
				Common: kit.Common{ID: "filter-view"}, Label: kit.Msg("web.filter.views"), Placeholder: kit.Msg("web.form.choose"),
				Value: chosen, OnChange: v.Choose, OptionsFn: func(t *rx.Track) []kit.Option {
					var options []kit.Option
					for _, name := range v.Names(t) {
						options = append(options, kit.Option{Value: name, Label: kit.Lit(name)})
					}
					return options
				},
			})
		}),
		h.If(active, func(ctx context.Context) h.Node {
			return h.Div(linksStyle.Sheet(), f.viewActions(), Button(ctx, kit.ButtonOpts{Label: kit.Msg("web.filter.forget"), Variant: kit.Outline,
				OnClick: func() { v.Forget(v.Active(rx.Untracked())) }}))
		}),
		h.If(unsaved, f.saveView),
	)
}

// viewActions are the buttons of the page for the view in use.
func (f *filters) viewActions() h.Node {
	v := f.Views
	if v.Actions == nil {
		return h.Fragment()
	}
	actions := func(t *rx.Track) []widgets.Action { return v.Actions(t, v.Active(t)) }
	shape := func(t *rx.Track) string {
		var out strings.Builder
		for _, a := range actions(t) {
			out.WriteString(actionShape(a) + " ")
		}
		return out.String()
	}
	return h.Key(shape, func(ctx context.Context, _ string) h.Node {
		var buttons []h.Item
		for i, first := range actions(rx.Untracked()) {
			o := actionOpts(ctx, first, func(t *rx.Track) widgets.Action { return at(actions(t), i) })
			o.Size, o.Variant = kit.SizeMd, kit.Outline // as the button beside it
			buttons = append(buttons, Button(ctx, o))
		}
		return h.Fragment(buttons...)
	})
}

// saveView asks for a name only when somebody wants to save: most people never do.
func (f *filters) saveView(ctx context.Context) h.Node {
	naming := rx.New(false)
	return h.Key(naming.Get, func(ctx context.Context, asked bool) h.Node {
		if !asked {
			return h.Div(Button(ctx, kit.ButtonOpts{Label: kit.Msg("web.filter.save"), Variant: kit.Outline, OnClick: func() { naming.Set(true) }}))
		}
		return f.nameView(ctx)
	})
}

func (f *filters) nameView(ctx context.Context) h.Node {
	name, field := rx.New(""), &h.ElRef{}
	rx.After(ctx, 0, field.Focus)
	save := func() {
		if text := strings.TrimSpace(name.Peek()); text != "" {
			f.Views.Save(text)
		}
	}
	return h.Form(fieldAndButtonStyle.Sheet(), h.OnSubmit(func(h.Event) { save() }, h.Prevent()),
		kit.TextField(ctx, kit.TextFieldOpts{
			Common: kit.Common{ID: "filter-name", Attrs: []h.Item{h.Ref(field)}}, Label: kit.Msg("web.filter.name"), Value: name, Autocomplete: "off",
		}),
		Button(ctx, kit.ButtonOpts{Label: kit.Msg("web.filter.keep"), Type: kit.TypeSubmit, Variant: kit.Outline,
			Common: kit.Common{Disabled: func(t *rx.Track) bool { return strings.TrimSpace(name.Get(t)) == "" }}}))
}
