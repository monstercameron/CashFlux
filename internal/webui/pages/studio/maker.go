// SPDX-License-Identifier: MIT

package studio

import (
	"context"
	"errors"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// sheet is what the maker needs for one tile. Missing means that the tile does not exist.
type sheet struct {
	studio.Form
	missing bool
}

// maker is where a tile is made or changed: what it looks like, and beside it what can be set.
func (p *page) maker(ctx context.Context) h.Node {
	return h.Key(p.at, func(ctx context.Context, asked address) h.Node {
		data := design.Read(ctx, func(ctx context.Context) (sheet, error) { return p.sheet(ctx, asked) })
		return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
			func(ctx context.Context) h.Node {
				return h.Div(kit.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "back"}, Label: kit.Msg("web.studio.back"), Variant: kit.Outline, OnClick: p.close}))
			},
			func(ctx context.Context) h.Node {
				return design.Load(ctx, design.LoadOpts[sheet]{Data: data, Lines: 8, View: func(ctx context.Context, now rx.Getter[sheet]) h.Node {
					form := now(rx.Untracked())
					switch {
					case form.missing:
						return design.Gone(ctx, p.close)
					case !form.CanEdit:
						return p.preview(ctx, rx.Const(form.Draft))
					}
					return p.bench(ctx, form)
				}})
			},
		}})
	})
}

// sheet reads the tile that the address asks for, with the words a new one starts with.
func (p *page) sheet(ctx context.Context, asked address) (sheet, error) {
	seed := studio.Seed{From: asked.from, Figure: asked.figure, PlaceID: asked.place}
	if asked.edit != design.OpenNew {
		seed = studio.Seed{TileID: asked.edit}
	}
	form, err := p.area.Form(ctx, seed)
	if errors.Is(err, kernel.ErrNotFound) {
		return sheet{missing: true}, nil
	}
	if err != nil || seed.TileID != "" {
		return sheet{Form: form}, err
	}
	switch title := form.Draft.Title; {
	case title != "":
		form.Draft.Title = i18n.T(ctx, "web.studio.copyOf", i18n.Str("name", title))
	case asked.from != "" && !slices.Contains(kinds, studio.Kind(asked.from)):
		form.Draft.Title = readyTitle(ctx, asked.from)
	}
	return sheet{Form: form}, nil
}

// bench has the tile as it would look now, and its settings.
func (p *page) bench(ctx context.Context, form sheet) h.Node {
	var draft *validate.TypedForm[studio.Draft]
	settings := func(ctx context.Context) h.Node {
		return p.settings(ctx, form, func(model *validate.TypedForm[studio.Draft]) {
			if draft == nil {
				draft = model
			}
		})
	}
	// The settings own the draft, so they are made first although the tile stands before them.
	made := settings(ctx)
	return widgets.Grid(ctx, widgets.GridOpts{Columns: 2, Gap: widgets.GapLG, Items: []widgets.GridItem{
		{Body: func(ctx context.Context) h.Node { return p.preview(ctx, draft.Value) }},
		{Body: func(context.Context) h.Node { return made }},
	}})
}

// preview draws the tile a moment after the last change. While the next one is worked out the one
// before stays.
func (p *page) preview(ctx context.Context, draft rx.Getter[studio.Draft]) h.Node {
	version := rx.New(0)
	rest := rx.Debounce(ctx, restBeforeTrying, func() { version.Update(func(n int) int { return n + 1 }) })
	first := true
	rx.WatchSync(ctx, func(t *rx.Track) {
		draft(t)
		if !first {
			rest()
		}
		first = false
	})
	shown := design.ReadBy(ctx, version.Get, func(ctx context.Context, _ int) (studio.Shown, error) {
		return p.area.Preview(ctx, draft(rx.Untracked()), studio.View{})
	})
	return h.Section(kit.Msg("web.studio.preview").Attr(ctx, "aria-label"), drawn(ctx, p.area, shown, false).panel(ctx))
}

// settings is the form of a tile. The fields are those of its kind.
func (p *page) settings(ctx context.Context, form sheet, keep func(*validate.TypedForm[studio.Draft])) h.Node {
	editor := design.EditorOpts[studio.Draft]{
		Title: kit.Msg("web.studio.new"), Initial: form.Draft, Close: p.close, SaveLabel: kit.Msg("web.studio.save"), Saved: kit.Msg("web.studio.saved"),
		Save: p.area.AddTile,
		Fields: func(model *validate.TypedForm[studio.Draft]) []widgets.FormField[studio.Draft] {
			keep(model)
			return tileFields(ctx, model, form.Form)
		},
	}
	if tileID := p.at(rx.Untracked()).edit; tileID != design.OpenNew {
		editor.Title = kit.Msg("web.studio.tile.change")
		editor.Save = func(ctx context.Context, draft studio.Draft) (kernel.Receipt, error) {
			return p.area.EditTile(ctx, studio.Edit{Draft: draft, Stamp: form.Stamp})
		}
		editor.RemoveLabel, editor.Removed = kit.Msg("web.studio.remove"), kit.Msg("web.studio.deleted")
		editor.Remove = func(ctx context.Context) (kernel.Receipt, error) { return p.area.RemoveTile(ctx, tileID) }
	}
	return widgets.Panel(ctx, widgets.PanelOpts{Title: editor.Title, HeadingLevel: 2, Body: func(ctx context.Context) h.Node { return design.Editor(ctx, editor) }})
}
