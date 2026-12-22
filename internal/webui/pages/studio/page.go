// SPDX-License-Identifier: MIT

// Package studio is the page where a household makes what CashFlux does not have by itself: tiles,
// figures, workflows and pages. page.go holds the page, look.go what its address asks for, answer.go
// what it says first, tiles.go, figures.go and figureform.go the views, maker.go and fields.go the
// form of a tile, tile.go, chart.go and values.go how a tile is drawn, here and on every board, and
// the copy files the wording.
package studio

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// page is the page while it is open.
type page struct {
	area    studio.API
	rc      *router.Context
	at      rx.Getter[address]
	tiles   *design.Data[studio.Page]
	figures *design.Data[studio.Figures]
	do      *design.Command
}

// Page returns the page on the studio area.
func Page(area studio.API) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		p := &page{area: area, rc: rc, at: at(rc), do: design.NewCommand(ctx)}
		p.tiles = design.Read(ctx, area.Page)
		p.figures = design.ReadBy(ctx, rx.At(rc.Query, searchKey), area.Figures)
		making := func(t *rx.Track) bool { return p.at(t).making() }
		add := widgets.Action{ID: "add", OnClick: p.add, Label: kit.Fn(func(t *rx.Track) string {
			return kit.Msg("web.studio.add." + p.at(t).view).Resolve(ctx)
		})}
		return h.Fragment(
			design.Page(ctx, design.PageOpts{
				Keys: map[string]func(){design.KeyAdd: func() {
					if now := p.at(rx.Untracked()); p.canEdit(rx.Untracked()) && !now.making() && now.drawer() == "" {
						p.add()
					}
				}},
				Title:    kit.Msg("web.studio.title"),
				Main:     &add,
				MainWhen: func(t *rx.Track) bool { return p.canAdd(t) && !making(t) },
				More:     p.more(),
				ViewOnly: func(t *rx.Track) bool { return p.tiles.Ready(t) && !p.canEdit(t) },
				Opening: func(t *rx.Track) *design.Opening {
					if making(t) {
						return nil
					}
					return p.opening(ctx, t)
				},
				Body: func(ctx context.Context) h.Node { return h.IfElse(making, p.maker, p.views) },
			}),
			p.drawer(ctx),
		)
	}
}

func (p *page) canEdit(t *rx.Track) bool { made, _ := p.tiles.Get(t); return made.CanEdit }

// canAdd reports that the head has the button. An empty view has it in its middle.
func (p *page) canAdd(t *rx.Track) bool {
	made, _ := p.tiles.Get(t)
	if p.at(t).view == figuresView {
		return made.CanEdit
	}
	return made.CanEdit && len(made.Tiles) > 0
}

func (p *page) add() { p.goTo(address{view: p.at(rx.Untracked()).view, open: design.OpenNew}) }

func (p *page) more() []widgets.MenuEntry {
	leads := func(id, href string) widgets.MenuEntry {
		return widgets.MenuEntry{ID: id, Label: kit.Msg("web.studio.more." + id), OnSelect: func() { p.rc.Navigate(href) }}
	}
	return []widgets.MenuEntry{
		leads("fields", "/settings?view=fields"), leads("files", "/artifacts"), leads("assistant", "/assistant"),
	}
}

// views are the kinds of things that are made here.
func (p *page) views(ctx context.Context) h.Node {
	chosen := rx.New(tilesView)
	rx.WatchSync(ctx, func(t *rx.Track) { chosen.Set(p.at(t).view) })
	tab := func(id string, body func(context.Context) h.Node) widgets.Tab {
		return widgets.Tab{ID: id, Label: kit.Msg("web.studio.view." + id), Body: body}
	}
	return widgets.Tabs(ctx, widgets.TabsOpts{
		Common: kit.Common{ID: "view"}, Label: kit.Msg("web.studio.view"), Value: chosen,
		Tabs: []widgets.Tab{tab(tilesView, p.tileList), tab(figuresView, p.figureList)},
		OnChange: func(view string) {
			p.rc.Navigate(address{view: view}.href(), router.WithReplace(), router.WithScroll(false))
		},
	})
}

// drawer shows what stands beside the page: what a tile can start with, a figure or its form.
func (p *page) drawer(ctx context.Context) h.Node {
	return design.Drawer(ctx, design.DrawerOpts{
		Key:   func(t *rx.Track) string { return p.at(t).drawer() },
		Ready: p.tiles.Ready,
		Close: p.close,
		Title: func(key string) kit.Text {
			switch asked := addressOf(key); {
			case asked.view != figuresView:
				return kit.Msg("web.studio.new")
			case asked.open == design.OpenNew:
				return kit.Msg("web.studio.figure.new")
			case asked.edit != "":
				return kit.Msg("web.studio.figure.edit")
			}
			return kit.Msg("web.studio.figure.title")
		},
		Body: func(ctx context.Context, key string, _ func()) h.Node {
			switch asked := addressOf(key); {
			case asked.view != figuresView:
				return p.starts(ctx, asked)
			case asked.open == design.OpenNew || asked.edit != "":
				return p.figureForm(ctx, asked)
			default:
				return p.figure(ctx, asked.open)
			}
		},
	})
}
