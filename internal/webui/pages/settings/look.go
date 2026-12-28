// SPDX-License-Identifier: MIT

package settings

import (
	"cmp"
	"context"
	"fmt"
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

// lookTopic is the look: what this browser has for itself, around what everyone in the household has. The
// keys stand last, and only once there is what stands above them, which would push them off the window.
func (p *page) lookTopic(ctx context.Context, missing *design.Data[absent]) h.Node {
	data := design.Read(ctx, p.area.Appearance)
	above := func(t *rx.Track) bool {
		_, asked := missing.Get(t)
		return asked && (data.Ready(t) || data.Err(t) != nil)
	}
	return h.Fragment(
		p.mode(ctx),
		orNotYet(appearance, missing, func(ctx context.Context) h.Node { return p.appearance(ctx, data) })(ctx),
		h.If(above, p.singleKeys),
	)
}

func (p *page) appearance(ctx context.Context, data *design.Data[settings.Appearance]) h.Node {
	speech := design.Read(ctx, p.area.Calendar)
	top := section{viewOnly: func(t *rx.Track) bool { now, ok := data.Get(t); return ok && !now.CanEdit }}
	return h.Fragment(
		p.language(ctx, speech),
		top.draw(ctx, design.Load(ctx, design.LoadOpts[settings.Appearance]{Data: data, Lines: 8, View: p.look})),
		drawerOf(ctx, p, data, func(id string) kit.Text {
			if id == coloursDrawer {
				return kit.Msg("web.settings.colours")
			}
			return kit.Msg("web.settings.menu")
		}, func(id string, a, b settings.Appearance) bool {
			return a.CanEdit == b.CanEdit && (id == menuDrawer || design.Same(a, b))
		}, func(ctx context.Context, now settings.Appearance, id string, close func()) h.Node {
			switch {
			case !now.CanEdit:
				return viewOnlyDrawer(ctx, close)
			case id == coloursDrawer:
				return p.colours(ctx, now, close)
			case id == menuDrawer:
				return p.menu(ctx, design.Field(data, func(a settings.Appearance) settings.Appearance { return a }), close)
			}
			return design.Gone(ctx, close)
		}),
	)
}

// language is the one the app speaks. It is here once there is more than one, in its own words.
func (p *page) language(ctx context.Context, data *design.Data[settings.Calendar]) h.Node {
	now := func(t *rx.Track) settings.Calendar { out, _ := data.Get(t); return out }
	return h.If(func(t *rx.Track) bool { return len(now(t).Languages) > 1 }, func(ctx context.Context) h.Node {
		pick := p.pick("look.language", func(t *rx.Track) string { return now(t).Language }, func(_ context.Context, t *rx.Track) []kit.Option {
			var out []kit.Option
			for _, each := range now(t).Languages {
				out = append(out, kit.Option{Value: each.Tag, Label: kit.Lit(each.Name), Attrs: []h.Item{h.Lang(each.Tag)}})
			}
			return out
		}, p.area.SetLanguage).helped()
		pick.can = func(t *rx.Track) bool { return now(t).CanEdit }
		return controls(ctx, kit.Text{}, pick)
	})
}

// singleKeys switches single-key shortcuts on or off for this browser only (WCAG 2.1.4).
func (p *page) singleKeys(ctx context.Context) h.Node {
	return controls(ctx, kit.Text{}, p.flag("look.singleKeys",
		design.SingleKeysEnabled(ctx),
		func(ctx context.Context, want bool) (kernel.Receipt, error) {
			design.SetSingleKeysEnabled(ctx, want)
			return kernel.Receipt{}, nil
		}).helped())
}

// mode is light or dark, which each browser has for itself.
func (p *page) mode(ctx context.Context) h.Node {
	now := widgets.NewModeToggle(ctx, widgets.ModeToggleOpts{StorageKey: "cashflux.mode"})
	const device = "device" // as the device has it
	return controls(ctx, kit.Text{}, p.show("look.mode", "",
		func(t *rx.Track) string { return cmp.Or(now.Preference()(t), device) }, rx.Const(""),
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
	show := func(key string, gallery design.GalleryLook, get func(settings.Look) string, put func(*settings.Look, string), shape func(settings.Appearance) string, choices func(context.Context, *rx.Track) []kit.Option) control {
		return p.show("look."+key, gallery, func(t *rx.Track) string { return get(now(t).Look) }, func(t *rx.Track) string { return shape(now(t)) }, choices, func(ctx context.Context, want string) (kernel.Receipt, error) {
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
	alike := func(settings.Appearance) string { return "" }
	theme := show("theme", design.GalleryPictures, func(l settings.Look) string { return l.Theme }, wear, alike,
		func(_ context.Context, t *rx.Track) []kit.Option { return themes(now(t)) }).helped()
	accent := show("accent", design.GalleryDots, func(l settings.Look) string { return l.Accent }, func(l *settings.Look, v string) { l.Accent = v },
		func(a settings.Appearance) string {
			return fmt.Sprint(a.Look.Theme, a.Accents, a.Look.Accent != "" && !slices.Contains(a.Accents, a.Look.Accent))
		},
		func(ctx context.Context, t *rx.Track) []kit.Option { return accents(ctx, now(t)) }).helped()
	all := []control{
		theme, accent,
		pick("scale", func(l settings.Look) string { return strconv.Itoa(l.Scale) }, func(l *settings.Look, v string) {
			if n, err := strconv.Atoi(v); err == nil {
				l.Scale = n
			}
		},
			func(ctx context.Context, t *rx.Track) []kit.Option { return scales(ctx, now(t).Look.Scale) }),
		show("corners", "", func(l settings.Look) string { return string(l.Corners) }, func(l *settings.Look, v string) { l.Corners = settings.Corners(v) }, alike,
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
		action := button("menu-change", "web.settings.change", p.open(menuDrawer))
		row.Actions = []widgets.Action{action}
		row.ActionLabels = []kit.Text{actionOf(ctx, action.Label, row.Title)}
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
		Answer: rx.Const([]design.Sentence{design.Say("web.settings.menu.text")}),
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

// wear puts a look on another theme. Colours that were chosen for the one before go.
func wear(look *settings.Look, theme string) { look.Theme, look.Accent, look.Own = theme, "", nil }

// themes are the ready-made colours, each with a small page that shows them.
func themes(now settings.Appearance) []kit.Option {
	inks := func(p settings.Palette, accent string) design.ThemeInks {
		return design.ThemeInks{Page: p.Page, Panel: p.Panel, Text: p.Text, Quiet: p.Quiet, MoneyIn: p.MoneyIn, Accent: accent}
	}
	out := make([]kit.Option, len(now.Themes))
	for i, each := range now.Themes {
		out[i] = kit.Option{Value: each.ID, Label: kit.Msg("web.settings.look.theme." + cmp.Or(each.ID, "standard")),
			Leading: design.ThemePicture(inks(each.Colours.Light, each.Accent.Light), inks(each.Colours.Dark, each.Accent.Dark))}
	}
	return out
}

// accents are the colour of the theme, those to offer instead, and one that an earlier version allowed.
func accents(ctx context.Context, now settings.Appearance) []kit.Option {
	out := []kit.Option{{Label: kit.Msg("web.settings.look.accent.standard"), Leading: design.InkDot(now.Accent.Light, now.Accent.Dark)}}
	for i, value := range now.Accents {
		label := kit.Lit(i18n.T(ctx, "web.settings.look.accent.number", i18n.Int("number", i+1)))
		if name, ok := accentNames[strings.TrimPrefix(value, "#")]; ok {
			label = kit.Msg("web.settings.look.accent." + name)
		}
		out = append(out, kit.Option{Value: value, Label: label, Leading: design.InkDot(value, value)})
	}
	if own := now.Look.Accent; own != "" && !slices.Contains(now.Accents, own) {
		out = append(out, kit.Option{Value: own, Label: kit.Msg("web.settings.look.accent.earlier"), Leading: design.InkDot(own, own)})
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
