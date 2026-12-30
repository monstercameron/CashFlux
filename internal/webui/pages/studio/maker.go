// SPDX-License-Identifier: MIT

package studio

import (
	"context"
	"errors"
	"reflect"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/pages"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// sheet is what the maker needs for one tile. Missing means that the tile does not exist.
type sheet struct {
	studio.Form
	missing bool
}

// maker is where a tile is made or changed: the household's tiles, the open one as it would look
// now, and its settings.
func (p *page) maker(ctx context.Context) h.Node {
	// The settings own the draft and the canvas follows it. Nothing is drawn while there is none.
	draft := rx.NewEqual(studio.Draft{}, func(a, b studio.Draft) bool { return reflect.DeepEqual(a, b) })
	empty := rx.New(false)
	showList := func(t *rx.Track) bool {
		made, ok := p.tiles.Get(t)
		return ok && len(made.Tiles) > 0
	}
	return design.Workbench(ctx, design.WorkbenchOpts{
		List:        p.tileNames,
		Canvas:      func(ctx context.Context) h.Node { return p.canvas(ctx, draft, empty) },
		Inspector:   func(ctx context.Context) h.Node { return p.inspector(ctx, draft, empty) },
		CanvasLabel: kit.Msg("web.studio.preview"), InspectorLabel: kit.Msg("web.studio.settings"),
		Open: rx.Const(true), ShowList: showList, Back: kit.Msg("web.studio.back"), Close: p.close,
	})
}

// tileNames leads from one tile to the next.
func (p *page) tileNames(ctx context.Context) h.Node {
	made := design.Read(ctx, func(ctx context.Context) (studio.TileList, error) { return p.Made.Tiles(ctx, studio.TilesQuery{}) })
	return design.Load(ctx, design.LoadOpts[studio.TileList]{Data: made, Lines: 6, View: func(ctx context.Context, made rx.Getter[studio.TileList]) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.studio.view.tiles"), Title: kit.Msg("web.studio.view.tiles"), Limit: 12, Rows: func(t *rx.Track) []design.Row {
			open := p.at(t).edit
			var rows []design.Row
			for _, board := range made(t).Boards {
				for _, tile := range board.Tiles {
					if isDamaged(tile.Trouble) {
						continue
					}
					row := design.Row{ID: tile.ID, Title: tile.Title, Href: changeTile(tile.ID).href()}
					if tile.ID == open {
						row.Detail = i18n.T(ctx, "web.studio.isOpen")
					}
					rows = append(rows, row)
				}
			}
			return rows
		}})
	}})
}

type canvasKey struct {
	id    string
	empty bool
}

// canvas is the tile as it would look now, and what it counts.
func (p *page) canvas(ctx context.Context, draft *rx.Signal[studio.Draft], empty *rx.Signal[bool]) h.Node {
	return h.Key(func(t *rx.Track) canvasKey { return canvasKey{id: draft.Get(t).ID, empty: empty.Get(t)} }, func(ctx context.Context, k canvasKey) h.Node {
		if k.empty {
			return h.Fragment()
		}
		if k.id == "" {
			return design.Panel(ctx, widgets.PanelOpts{Body: func(ctx context.Context) h.Node { return widgets.Skeleton(ctx, widgets.SkeletonOpts{Lines: 6}) }})
		}
		rested := rx.NewEqual(draft.Peek(), func(a, b studio.Draft) bool { return reflect.DeepEqual(a, b) })
		rest := rx.Debounce(ctx, restBeforeTrying, func() { rested.Set(draft.Peek()) })
		rx.WatchSync(ctx, func(t *rx.Track) { draft.Get(t); rest() })
		shown := design.ReadBy(ctx, func(t *rx.Track) string { return shape(rested.Get(t)) }, func(ctx context.Context, _ string) (studio.Shown, error) {
			return p.Made.Preview(ctx, rested.Peek(), studio.View{})
		})
		// The steps say what came out of them by the tile that is shown, never by an answer that another one overtook.
		rx.WatchSync(ctx, func(t *rx.Track) {
			if now, ok := shown.Get(t); ok {
				p.worked.Set(now.Steps)
			}
		})
		return stacked(ctx,
			func(ctx context.Context) h.Node { return p.source().drawn(ctx, shown, false).panel(ctx, 2) },
			// What it counts comes with the tile above it, which is much higher than the lines that stand in for it.
			func(ctx context.Context) h.Node {
				return h.If(func(t *rx.Track) bool { _, ok := shown.Get(t); return ok || shown.Err(t) != nil }, func(ctx context.Context) h.Node {
					return p.counts(ctx, func(t *rx.Track) string { return countedKey(rested.Get(t)) }, func(ctx context.Context) ([]counted, error) {
						return p.countedIn(ctx, rested.Peek())
					})
				})
			})
	})
}

// inspector reads the tile that the address asks for and shows its settings.
func (p *page) inspector(ctx context.Context, draft *rx.Signal[studio.Draft], empty *rx.Signal[bool]) h.Node {
	return h.Key(p.at, func(ctx context.Context, asked address) h.Node {
		draft.Set(studio.Draft{})
		data := design.Read(ctx, func(ctx context.Context) (sheet, error) { return p.sheet(ctx, asked) })
		// It follows what is shown, and not each reading: one that a newer one overtook ends with an error.
		rx.WatchSync(ctx, func(t *rx.Track) {
			now, ok := data.Get(t)
			empty.Set(now.missing || !ok && data.Err(t) != nil)
		})
		return design.Load(ctx, design.LoadOpts[sheet]{Data: data, Lines: 8, View: func(ctx context.Context, now rx.Getter[sheet]) h.Node {
			return design.Anew(ctx, now, sameSheet, func(ctx context.Context, form sheet) h.Node {
				switch {
				case form.missing:
					return design.Gone(ctx, p.close)
				case !form.CanEdit:
					draft.Set(form.Draft)
					return h.P(ds.Muted, kit.Msg("web.studio.canLook").Node(ctx))
				}
				if asked.edit == design.OpenNew {
					form.Draft.ID = design.Remembered(ctx, "id", func() string { return form.Draft.ID })
				}
				return p.settings(ctx, asked, form, draft)
			})
		}})
	})
}

// sameSheet compares what the form is made of. A tile that nobody has saved gets another id each time.
func sameSheet(a, b sheet) bool {
	if a.Stamp == "" {
		b.Draft.ID = a.Draft.ID
	}
	return design.Same(a, b)
}

// sheet reads the tile that the address asks for, with the words a new one starts with.
func (p *page) sheet(ctx context.Context, asked address) (sheet, error) {
	seed := studio.Seed{From: asked.from, Figure: asked.figure, PlaceID: asked.place}
	if asked.edit != design.OpenNew {
		seed = studio.Seed{TileID: asked.edit}
	}
	form, err := p.form(ctx, seed, asked)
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
		form.Draft = applyStarter(form.Draft, readyTitle(ctx, asked.from), readyBelow(ctx, asked.from))
	}
	return sheet{Form: form}, nil
}

// form is the tile to change or to start with, made of steps when the address asks for that.
func (p *page) form(ctx context.Context, seed studio.Seed, asked address) (studio.Form, error) {
	form, err := p.Made.Form(ctx, seed)
	if err == nil && asked.as == string(studio.Steps) && canBeSteps(form.Draft.Kind) {
		form.Draft, err = p.Made.ToSteps(ctx, form.Draft)
	}
	return form, err
}

// settings is the form of a tile. The fields are those of its kind.
func (p *page) settings(ctx context.Context, asked address, form sheet, draft *rx.Signal[studio.Draft]) h.Node {
	save, closeEditor := p.tileSaveAndClose(asked)
	editor := design.EditorOpts[studio.Draft]{
		Title: kit.Msg("web.studio.new"), Initial: form.Draft, Close: closeEditor, SaveLabel: kit.Msg("web.studio.save"), Saved: kit.Msg("web.studio.saved"),
		Save: save, History: true, Says: p.inWords,
		Fields: func(model *validate.TypedForm[studio.Draft]) []widgets.FormField[studio.Draft] {
			return p.tileFields(ctx, model, form.Form)
		},
		Shown: func(model *validate.TypedForm[studio.Draft], _ []widgets.FormField[studio.Draft]) {
			rx.WatchSync(ctx, func(t *rx.Track) { draft.Set(model.Value(t)) })
		},
	}
	if canBeSteps(form.Draft.Kind) {
		steps := asked
		steps.as = string(studio.Steps)
		editor.Links = []widgets.Action{{ID: "steps", Label: kit.Msg("web.studio.steps.turn"), Href: steps.href()}}
	}
	if asked.edit != design.OpenNew {
		editor.Title = kit.Msg("web.studio.tile.change")
		editor.Save = p.replaces(form.Stamp)
		editor.Reload = func(ctx context.Context) (studio.Draft, func(context.Context, studio.Draft) (kernel.Receipt, error), error) {
			newest, err := p.form(ctx, studio.Seed{TileID: asked.edit}, asked)
			return newest.Draft, p.replaces(newest.Stamp), err
		}
		editor.RemoveLabel, editor.Removed = kit.Msg("web.studio.remove"), kit.Msg("web.studio.deleted")
		editor.Remove = func(ctx context.Context) (kernel.Receipt, error) { return p.Made.RemoveTile(ctx, asked.edit) }
	}
	return design.Panel(ctx, widgets.PanelOpts{Title: editor.Title, HeadingLevel: 2, Body: func(ctx context.Context) h.Node {
		return stacked(ctx,
			func(ctx context.Context) h.Node { return p.doubts(ctx, asked.edit) },
			func(ctx context.Context) h.Node { return design.Editor(ctx, editor) })
	}})
}

// tileSaveAndClose returns the save and close handlers for a new tile, returning to the originating
// custom page when the saved tile stays placed on it.
func (p *page) tileSaveAndClose(asked address) (func(context.Context, studio.Draft) (kernel.Receipt, error), func()) {
	if asked.edit != design.OpenNew || asked.place == "" || p.Pages == nil {
		return p.Made.AddTile, p.close
	}
	returnTo := ""
	save := func(ctx context.Context, d studio.Draft) (kernel.Receipt, error) {
		receipt, err := p.Made.AddTile(ctx, d)
		if err == nil && slices.Contains(d.Places, asked.place) {
			returnTo = p.pageSlugHref(ctx, asked.place, "")
		}
		return receipt, err
	}
	closeEditor := func() {
		if returnTo != "" {
			p.rc.Navigate(returnTo)
			return
		}
		p.close()
	}
	return save, closeEditor
}

func (p *page) pageSlugHref(ctx context.Context, id, suffix string) string {
	list, err := p.Pages.List(ctx)
	if err != nil {
		return ""
	}
	i := slices.IndexFunc(list.Pages, func(row pages.Row) bool { return row.ID == id })
	if i < 0 || list.Pages[i].Slug == "" {
		return ""
	}
	return pageHref(list.Pages[i].Slug) + suffix
}

// replaces saves a tile over the one with this stamp.
func (p *page) replaces(stamp kernel.Stamp) func(context.Context, studio.Draft) (kernel.Receipt, error) {
	return func(ctx context.Context, draft studio.Draft) (kernel.Receipt, error) {
		return p.Made.EditTile(ctx, studio.Edit{Draft: draft, Stamp: stamp})
	}
}

// inWords says under the settings on a phone what the tile shows now, because the tile itself is on
// the other side of the switch there.
func (p *page) inWords(ctx context.Context, draft studio.Draft) ([]design.Sentence, error) {
	if !p.phone(rx.Untracked()) {
		return nil, nil
	}
	shown, err := p.Made.Preview(ctx, draft, studio.View{})
	if err == nil {
		design.WhenHeard(ctx, func() { p.worked.Set(shown.Steps) })
	}
	if err != nil || shown.Waiting || shown.Empty || shown.Trouble != nil {
		return nil, err
	}
	if now := says(ctx, shown); now != nil {
		return []design.Sentence{*now}, nil
	}
	return nil, nil
}
