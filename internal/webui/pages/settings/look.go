// SPDX-License-Identifier: MIT

package settings

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// menuDrawer chooses the pages of the menu.
const menuDrawer = "menu"

func (p *page) appearance(ctx context.Context) h.Node {
	data := design.Read(ctx, p.area.Appearance)
	top := section{viewOnly: func(t *rx.Track) bool { now, ok := data.Get(t); return ok && !now.CanEdit }}
	return h.Fragment(
		top.draw(ctx, design.Load(ctx, design.LoadOpts[settings.Appearance]{Data: data, Lines: 8, View: p.look})),
		p.drawer(ctx, data.Ready, func(id string) kit.Text {
			if id == coloursDrawer {
				return kit.Msg("web.settings.colours")
			}
			return kit.Msg("web.settings.menu")
		}, func(ctx context.Context, id string, close func()) h.Node {
			now := data.Peek()
			switch {
			case !now.CanEdit:
				return design.Gone(ctx, close)
			case id == coloursDrawer:
				return p.colours(ctx, now, close)
			case id == menuDrawer:
				return p.menu(ctx, design.Field(data, func(a settings.Appearance) settings.Appearance { return a }), close)
			}
			return design.Gone(ctx, close)
		}),
	)
}

// mode is light or dark, which each browser has for itself.
func (p *page) mode(ctx context.Context) h.Node {
	now := widgets.NewModeToggle(ctx, widgets.ModeToggleOpts{})
	const device = "device" // as the device has it
	return controls(ctx, kit.Text{}, p.pick("look.mode",
		func(t *rx.Track) string { return cmp.Or(now.Preference()(t), device) },
		fixed(options("web.settings.look.mode.", device, "light", "dark", "contrast")...),
		func(_ context.Context, want string) (kernel.Receipt, error) {
			if want == device {
				want = ""
			}
			now.Set(want)
			return kernel.Receipt{}, nil
		}).helped())
}

// look is about colours, sizes and shapes. Each change is saved on top of the look as it is then.
func (p *page) look(ctx context.Context, now rx.Getter[settings.Appearance]) h.Node {
	pick := func(key string, get func(settings.Look) string, put func(*settings.Look, string), choices func(context.Context, *rx.Track) []kit.Option) control {
		return p.pick("look."+key, func(t *rx.Track) string { return get(now(t).Look) }, choices, func(ctx context.Context, want string) (kernel.Receipt, error) {
			look := now(rx.Untracked()).Look
			put(&look, want)
			return p.area.SetLook(ctx, look)
		})
	}
	flag := func(key string, get func(settings.Look) bool, put func(*settings.Look, bool)) control {
		return p.flag("look."+key, func(t *rx.Track) bool { return get(now(t).Look) }, func(ctx context.Context, want bool) (kernel.Receipt, error) {
			look := now(rx.Untracked()).Look
			put(&look, want)
			return p.area.SetLook(ctx, look)
		}).helped()
	}
	accent := pick("accent", func(l settings.Look) string { return l.Accent }, func(l *settings.Look, v string) { l.Accent = v },
		func(ctx context.Context, t *rx.Track) []kit.Option { return accents(ctx, now(t)) }).helped()
	all := []control{
		accent,
		pick("scale", func(l settings.Look) string { return strconv.Itoa(l.Scale) }, func(l *settings.Look, v string) { l.Scale, _ = strconv.Atoi(v) },
			func(ctx context.Context, t *rx.Track) []kit.Option { return scales(ctx, now(t).Look.Scale) }),
		pick("corners", func(l settings.Look) string { return string(l.Corners) }, func(l *settings.Look, v string) { l.Corners = settings.Corners(v) },
			fixed(options("web.settings.look.corners.", string(settings.CornersSoft), string(settings.CornersSquare), string(settings.CornersRound))...)),
		pick("typeface", func(l settings.Look) string { return string(l.Typeface) }, func(l *settings.Look, v string) { l.Typeface = settings.Typeface(v) },
			fixed(options("web.settings.look.typeface.", string(settings.TypefaceCashFlux), string(settings.TypefaceDevice), string(settings.TypefaceSerif))...)),
		flag("compact", func(l settings.Look) bool { return l.Compact }, func(l *settings.Look, v bool) { l.Compact = v }),
		flag("still", func(l settings.Look) bool { return l.Still }, func(l *settings.Look, v bool) { l.Still = v }),
	}
	for i := range all {
		all[i].can = func(t *rx.Track) bool { return now(t).CanEdit }
	}
	return h.Fragment(
		controls(ctx, kit.Text{}, all...),
		design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.settings.look.more"), Rows: func(t *rx.Track) []design.Row {
			seen := now(t)
			rows := []design.Row{
				p.coloursRow(ctx, seen), p.menuRow(ctx, seen),
			}
			if seen.CanEdit && !seen.Standard {
				rows = append(rows, p.standardRow(ctx, seen))
			}
			return rows
		}}),
	)
}

func (p *page) menuRow(ctx context.Context, now settings.Appearance) design.Row {
	hidden := 0
	for _, page := range now.Pages {
		if page.Hidden {
			hidden++
		}
	}
	row := design.Row{ID: menuDrawer, Title: i18n.T(ctx, "web.settings.menu"), Detail: counted(ctx, "menu.hidden", hidden)}
	if now.CanEdit {
		row.Actions = []widgets.Action{button("menu-change", "web.settings.change", p.open(menuDrawer))}
	}
	return row
}

// standardRow gives back the whole look of CashFlux, once something is different.
func (p *page) standardRow(ctx context.Context, now settings.Appearance) design.Row {
	return design.Row{ID: "standard", Title: i18n.T(ctx, "web.settings.look.back"), Detail: i18n.T(ctx, "web.settings.look.back.text"),
		Actions: []widgets.Action{button("standard-do", "web.settings.look.back.do", func() {
			p.do(kit.Msg("web.settings.look.back.done"), func(ctx context.Context) (kernel.Receipt, error) {
				return p.area.SetLook(ctx, settings.Look{Scale: 100})
			})
		})},
	}
}

// menu shows or hides each page with a switch.
func (p *page) menu(ctx context.Context, now rx.Getter[settings.Appearance], close func()) h.Node {
	return design.Record(ctx, design.RecordOpts{
		Answer: rx.Const([]design.Sentence{design.Say("web.settings.menu.text")}), Close: close,
		Sections: []design.Section{{Title: kit.Msg("web.settings.menu.pages"), Body: func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.settings.menu.pages"), Plain: true, Rows: func(t *rx.Track) []design.Row {
				all := now(t).Pages
				rows := make([]design.Row, len(all))
				for i, entry := range all {
					name := i18n.T(ctx, "web.settings.page."+entry.ID)
					rows[i] = design.Row{ID: entry.ID, Title: name, Switch: &design.Switch{On: !entry.Hidden, Label: name, Set: func(shown bool) {
						p.do(kit.Msg("web.settings.saved"), func(ctx context.Context) (kernel.Receipt, error) { return p.area.SetPageHidden(ctx, entry.ID, !shown) })
					}}}
				}
				return rows
			}})
		}}},
	})
}

// accentNames are the names of the colours that the kernel offers.
var accentNames = map[string]string{
	"2e8b57": "green", "1f8a94": "teal", "3f7fc4": "blue", "8b6cc9": "purple", "c45a86": "pink", "a8732a": "amber",
}

// accents are CashFlux's own colour, those to offer instead, and one that an earlier version allowed.
func accents(ctx context.Context, now settings.Appearance) []kit.Option {
	out := []kit.Option{{Label: kit.Msg("web.settings.look.accent.standard")}}
	for i, value := range now.Accents {
		label := kit.Lit(i18n.T(ctx, "web.settings.look.accent.number", i18n.Int("number", i+1)))
		if name, ok := accentNames[strings.TrimPrefix(value, "#")]; ok {
			label = kit.Msg("web.settings.look.accent." + name)
		}
		out = append(out, kit.Option{Value: value, Label: label})
	}
	if own := now.Look.Accent; own != "" && !slices.Contains(now.Accents, own) {
		out = append(out, kit.Option{Value: own, Label: kit.Msg("web.settings.look.accent.earlier")})
	}
	return out
}

// scales are the sizes to offer, and the saved one when it is another.
func scales(ctx context.Context, saved int) []kit.Option {
	all := []int{90, 100, 110, 125, 150, 175, 200}
	if saved > 0 && !slices.Contains(all, saved) {
		all = append(all, saved)
		slices.Sort(all)
	}
	out := make([]kit.Option, len(all))
	for i, percent := range all {
		value := strconv.Itoa(percent)
		out[i] = kit.Option{Value: value, Label: kit.Lit(i18n.T(ctx, "web.settings.look.percent", i18n.Str("value", value)))}
	}
	return out
}
