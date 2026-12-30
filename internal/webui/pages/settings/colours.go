// SPDX-License-Identifier: MIT

package settings

import (
	"context"
	"fmt"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// coloursDrawer chooses the household's own colours.
const coloursDrawer = "colours"

// swatch is one colour of a palette. Its name is the one that the kernel gives it.
type swatch struct {
	name string
	of   func(*settings.Palette) *string
}

func swatches() []swatch {
	return []swatch{
		{"page", func(p *settings.Palette) *string { return &p.Page }},
		{"panel", func(p *settings.Palette) *string { return &p.Panel }},
		{"text", func(p *settings.Palette) *string { return &p.Text }},
		{"quiet", func(p *settings.Palette) *string { return &p.Quiet }},
		{"moneyIn", func(p *settings.Palette) *string { return &p.MoneyIn }},
		{"wrong", func(p *settings.Palette) *string { return &p.Wrong }},
	}
}

// readable is what the kernel says about the colours in the form, by "light.text".
type readable = *rx.Signal[map[string]settings.Contrast]

// colours is the form with both palettes. The kernel measures every draft, and a colour that is hard
// to read says so and offers the nearest one that is not.
func (p *page) colours(ctx context.Context, now settings.Appearance, close func()) h.Node {
	seen := rx.NewEqual(map[string]settings.Contrast{}, nil)
	with := func(own settings.OwnColours) settings.Look {
		look := now.Look
		look.Own = &own
		return look
	}
	return design.Editor(ctx, design.EditorOpts[settings.OwnColours]{
		Initial: now.Colours, Stored: true, Close: close, HeadingLevel: 3, SaveLabel: kit.Msg("web.settings.colours.save"), Saved: kit.Msg("web.settings.colours.saved"),
		Fields: func(model *validate.TypedForm[settings.OwnColours]) []widgets.FormField[settings.OwnColours] {
			out := paletteFields(model, seen, "light", func(own *settings.OwnColours) *settings.Palette { return &own.Light })
			return append(out, paletteFields(model, seen, "dark", func(own *settings.OwnColours) *settings.Palette { return &own.Dark })...)
		},
		Says: func(ctx context.Context, own settings.OwnColours) ([]design.Sentence, error) {
			all, err := p.area.CheckLook(ctx, with(own))
			if err != nil {
				return nil, err
			}
			measured := make(map[string]settings.Contrast, len(all))
			for _, one := range all {
				measured[lightOrDark(one.Dark)+"."+one.Field] = one
			}
			design.WhenHeard(ctx, func() { seen.Set(measured) })
			return verdict(all), nil
		},
		Save: func(ctx context.Context, own settings.OwnColours) (kernel.Receipt, error) {
			return p.then(p.area.SetLook(ctx, with(own)))
		},
	})
}

// verdict says whether the colours can be saved. The colour of buttons has no field here.
func verdict(all []settings.Contrast) []design.Sentence {
	faint, buttons := 0, false
	for _, one := range all {
		switch {
		case one.Enough:
		case one.Field == "accent":
			buttons = true
		default:
			faint++
		}
	}
	var out []design.Sentence
	if faint > 0 {
		out = append(out, design.SayCount("web.settings.colours.faint", faint))
	}
	if buttons {
		out = append(out, design.Say("web.settings.colours.buttons"))
	}
	if len(out) == 0 {
		out = append(out, design.Say("web.settings.colours.fine"))
	}
	return out
}

func lightOrDark(dark bool) string {
	if dark {
		return "dark"
	}
	return "light"
}

func paletteFields(model *validate.TypedForm[settings.OwnColours], seen readable, mode string, of func(*settings.OwnColours) *settings.Palette) []widgets.FormField[settings.OwnColours] {
	out := []widgets.FormField[settings.OwnColours]{
		{Field: widgets.Field{Name: mode, Kind: widgets.FieldHeading, Label: kit.Msg("web.settings.colours." + mode)}},
	}
	for _, one := range swatches() {
		name := mode + "." + one.name
		field := widgets.Field{Name: name, Label: kit.Msg("web.settings.colours." + one.name), Render: func(ctx context.Context, b widgets.FieldBinding) h.Node {
			return colourField(ctx, b, mode, one.name, func(t *rx.Track) (settings.Contrast, bool) {
				found, ok := seen.Get(t)[name]
				return found, ok
			})
		}}
		out = append(out, design.TextInput(model, field,
			func(own settings.OwnColours) string { return *one.of(of(&own)) },
			func(own *settings.OwnColours, value string) { *one.of(of(own)) = value }))
	}
	return out
}

// colourField chooses one colour and says below it how easily it can be read. The page and the
// panel are what the others stand on, so there is nothing to say about them.
func colourField(ctx context.Context, b widgets.FieldBinding, mode, name string, contrast func(*rx.Track) (settings.Contrast, bool)) h.Node {
	value := rx.New(b.Value.Peek())
	rx.WatchSync(ctx, func(t *rx.Track) { value.Set(b.Value.Get(t)) })
	label := kit.Fn(func(t *rx.Track) string {
		return i18n.T(ctx, "web.settings.colours.in."+mode, design.Named("name", b.Label.Getter(ctx)(t)))
	})
	is := func(want func(settings.Contrast) bool) rx.Getter[bool] {
		return func(t *rx.Track) bool { now, ok := contrast(t); return ok && want(now) }
	}
	return h.Fragment(
		kit.ColorField(ctx, kit.ColorFieldOpts{
			Common: kit.Common{ID: b.ID, AriaLabel: label, Disabled: b.Disabled, Attrs: []h.Item{h.Ref(b.Ref)}},
			Label:  b.Label, Value: value, ShowHex: true, OnInput: b.Set,
		}),
		h.If(is(func(settings.Contrast) bool { return true }), func(ctx context.Context) h.Node {
			return h.P(ds.Prose, h.Text(func(t *rx.Track) string {
				now, _ := contrast(t)
				key := "web.settings.colours.faintly"
				if now.Enough {
					key = "web.settings.colours.easily"
				}
				return i18n.T(ctx, key, i18n.Str("ratio", fmt.Sprintf("%d.%d", now.Tenths/10, now.Tenths%10)))
			}))
		}),
		h.If(is(func(c settings.Contrast) bool { return c.Better != "" }), func(ctx context.Context) h.Node {
			return h.Div(design.Button(ctx, kit.ButtonOpts{
				Common: kit.Common{ID: b.ID + "-better"}, Label: kit.Msg("web.settings.colours.better." + name), Variant: kit.Outline,
				OnClick: func() {
					if now, ok := contrast(rx.Untracked()); ok && now.Better != "" {
						b.Set(now.Better)
					}
				},
			}))
		}),
		h.If(is(func(c settings.Contrast) bool { return !c.Enough && c.Better == "" }), func(ctx context.Context) h.Node {
			return h.P(ds.Prose, kit.Msg("web.settings.colours.ground").Node(ctx))
		}),
	)
}

// coloursRow opens the form, or goes back to the colours of CashFlux.
func (p *page) coloursRow(ctx context.Context, now settings.Appearance) design.Row {
	row := design.Row{ID: coloursDrawer, Title: i18n.T(ctx, "web.settings.colours"), Detail: i18n.T(ctx, "web.settings.colours.ours")}
	if now.Look.Own != nil {
		row.Detail = i18n.T(ctx, "web.settings.colours.own")
	}
	if !now.CanEdit {
		return row
	}
	if now.Look.Own != nil {
		back := button("colours-ours", "web.settings.colours.back", func() {
			p.do(kit.Msg("web.settings.colours.saved"), func(ctx context.Context) (kernel.Receipt, error) {
				look := now.Look
				look.Own = nil
				return p.area.SetLook(ctx, look)
			})
		})
		row.Actions = append(row.Actions, back)
		row.ActionLabels = append(row.ActionLabels, actionOf(ctx, back.Label, row.Title))
	}
	change := button("colours-change", "web.settings.change", p.open(coloursDrawer))
	row.Actions = append(row.Actions, change)
	row.ActionLabels = append(row.ActionLabels, actionOf(ctx, change.Label, row.Title))
	return row
}
