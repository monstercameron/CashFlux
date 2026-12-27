// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// ConfirmNameOpts parameterises ConfirmName.
type ConfirmNameOpts struct {
	Open  *rx.Signal[bool]
	Title kit.Text
	// Text says what will be gone, and what stays.
	Text kit.Text
	// Button names what happens: "Erase this device".
	Button kit.Text
	// Name is what has to be typed. While it is empty that is the word "delete".
	Name rx.Getter[string]
	// Other is a safer way out, such as saving a backup first.
	Other *widgets.Action
	Do    func()
}

// ConfirmName is the dialog for what cannot be taken back: its button works once the name is typed.
// Everything else has Undo and does not ask.
func ConfirmName(ctx context.Context, o ConfirmNameOpts) h.Node {
	typed, field := rx.New(""), &h.ElRef{}
	rx.WatchSync(ctx, func(t *rx.Track) {
		if o.Open.Get(t) {
			typed.Set("")
		}
	})
	language := i18n.Locale(ctx)
	name := func(t *rx.Track) string {
		language(t)
		if name := strings.TrimSpace(o.Name(t)); name != "" {
			return name
		}
		return i18n.T(ctx, "web.confirm.word")
	}
	matches := func(t *rx.Track) bool { return strings.EqualFold(strings.TrimSpace(typed.Get(t)), name(t)) }
	actions := []widgets.Action{
		{ID: "cancel", Label: kit.Msg("web.cancel"), Variant: kit.Ghost},
		{ID: "confirm", Label: o.Button, Variant: kit.Danger, OnClick: o.Do, Disabled: func(t *rx.Track) bool { return !matches(t) }},
	}
	if o.Other != nil {
		actions = append(actions[:1:1], opens(ctx, *o.Other), actions[1])
	}
	return widgets.Dialog(ctx, widgets.DialogOpts{Alert: true, SurfaceOpts: widgets.SurfaceOpts{
		Open: o.Open, Title: o.Title, Text: o.Text, Dismissible: true, InitialFocus: field, Actions: WithSigns(ctx, actions),
		Body: func(ctx context.Context) h.Node {
			return kit.TextField(ctx, kit.TextFieldOpts{
				Common: kit.Common{Attrs: []h.Item{h.Ref(field)}}, Value: typed, Autocomplete: "off", NoSpellcheck: true,
				Label: kit.Fn(func(t *rx.Track) string {
					language(t)
					return i18n.T(ctx, "web.confirm.type", i18n.Str("name", name(t)))
				}),
			})
		},
	}})
}
