// SPDX-License-Identifier: MIT

// Package studio is the page where a household makes what CashFlux does not have by itself: tiles,
// figures and pages. page.go holds the page, look.go what its address asks for, answer.go what it
// says first, samples.go the finished tiles to start from, tiles.go and wall.go the household's
// own, doubts.go what a tile of an earlier version no longer shows, maker.go, fields.go,
// recordfields.go, stepfields.go and stepparts.go the form of a tile, counts.go what a tile counts
// and leaves out, figures.go and figureform.go the figures, pagelist.go the pages, flows.go, flow.go,
// flowhistory.go, flowform.go, flowcondition.go, flowaction.go and flowwords.go the workflows,
// tile.go, evidence.go, chart.go and values.go how a tile is drawn, here and on every board, and the
// copy files the wording.
package studio

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/pages"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/stopgap"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// Areas are what the page works with. Without Pages or Workflows it leaves that view out.
type Areas struct {
	Made      studio.API
	Pages     pages.API
	Workflows workflows.API
	// Picture reads a picture from the household's files. Without it a tile only says what it shows.
	Picture Picture
}

// Picture reads a file by its id.
type Picture func(ctx context.Context, fileID string) (design.PickedFile, error)

// pageSource adapts either a combined WallOpen read or a plain studio.Page read.
type pageSource struct {
	get   func(*rx.Track) (studio.Page, bool)
	ready func(*rx.Track) bool
}

func (s pageSource) Get(t *rx.Track) (studio.Page, bool) { return s.get(t) }
func (s pageSource) Ready(t *rx.Track) bool              { return s.ready(t) }

// wallOpener is implemented by studio.service so /studio opening reads Page, Tiles, and Shown once.
type wallOpener interface {
	OpenWall(ctx context.Context, q studio.TilesQuery) (studio.WallOpen, error)
}

// wallStarter is implemented by studio.service so /studio can render the first board immediately
// without blocking on secondary boards or whole-wall troubles.
type wallStarter interface {
	OpenWallStart(ctx context.Context, q studio.TilesQuery) (studio.WallStart, error)
}

type fullWallResult struct {
	open   studio.WallOpen
	loaded bool
}

type pagesResult struct {
	list   pages.List
	loaded bool
}

type flowsResult struct {
	page   workflows.Page
	loaded bool
}

// page is the page while it is open.
type page struct {
	Areas
	rc       *router.Context
	at       rx.Getter[address]
	tiles    pageSource
	started  *design.Data[studio.WallStart]
	needFull *rx.Signal[bool]
	opened   *design.Data[fullWallResult]
	// own are the pages of the household, or nil without that view.
	own *design.Data[pagesResult]
	// flows are the workflows, or nil without that view.
	flows *design.Data[flowsResult]
	do    *design.Command
	// phone reports that the settings of a tile and the tile itself do not fit on the screen together.
	phone rx.Getter[bool]
	// looked is what the tiles were looked through for last. Whoever closes a tile is back there.
	looked *rx.Signal[address]
	// worked is what came out of each step of the tile that is being made.
	worked *rx.Signal[[]studio.StepShown]
}

func (p *page) requestFull() {
	if p.needFull != nil && !p.needFull.Peek() {
		p.needFull.Set(true)
	}
}

func (p *page) wireWallLoads(ctx context.Context) {
	starter, hasStart := p.Made.(wallStarter)
	opener, hasOpen := p.Made.(wallOpener)
	switch {
	case hasStart && hasOpen:
		p.started = design.Read(ctx, func(ctx context.Context) (studio.WallStart, error) {
			return starter.OpenWallStart(ctx, studio.TilesQuery{})
		})
		p.needFull = rx.New(false)
		p.opened = design.ReadBy(ctx, p.needFull.Get, func(ctx context.Context, need bool) (fullWallResult, error) {
			if !need {
				return fullWallResult{}, nil
			}
			got, err := opener.OpenWall(ctx, studio.TilesQuery{})
			return fullWallResult{open: got, loaded: err == nil}, err
		})
		p.watchFullNeeded(ctx)
		p.tiles = pageSource{
			get: func(t *rx.Track) (studio.Page, bool) {
				if p.needFull.Get(t) {
					if full, ok := p.opened.Get(t); ok && full.loaded {
						return full.open.Page, true
					}
				}
				st, ok := p.started.Get(t)
				return st.Page, ok
			},
			ready: p.started.Ready,
		}
	case hasOpen:
		p.opened = design.Read(ctx, func(ctx context.Context) (fullWallResult, error) {
			got, err := opener.OpenWall(ctx, studio.TilesQuery{})
			return fullWallResult{open: got, loaded: err == nil}, err
		})
		p.tiles = pageSource{
			get: func(t *rx.Track) (studio.Page, bool) {
				all, ok := p.opened.Get(t)
				return all.open.Page, ok && all.loaded
			},
			ready: p.opened.Ready,
		}
	default:
		data := design.Read(ctx, p.Made.Page)
		p.tiles = pageSource{get: data.Get, ready: data.Ready}
	}
}

func (p *page) watchFullNeeded(ctx context.Context) {
	var idleTimer *time.Timer
	context.AfterFunc(ctx, func() {
		if idleTimer != nil {
			idleTimer.Stop()
		}
	})
	rx.WatchSync(ctx, func(t *rx.Track) {
		now := p.at(t)
		if now.view != tilesView || now.making() || now.drawer() != "" {
			p.requestFull()
			return
		}
		if st, ok := p.started.Get(t); ok && !st.Complete && !p.needFull.Peek() {
			if wallFullIdleDelay <= 0 {
				rx.AfterCommit(ctx, p.requestFull)
				return
			}
			if idleTimer == nil {
				stopgap.AfterFirstPaint(ctx, func() {
					if ctx.Err() != nil || p.needFull.Peek() || idleTimer != nil {
						return
					}
					idleTimer = time.AfterFunc(wallFullIdleDelay, func() {
						if ctx.Err() == nil {
							p.requestFull()
						}
					})
				})
			}
		}
	})
}

// Page returns the page on the areas.
func Page(areas Areas) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		p := &page{Areas: areas, rc: rc, at: at(rc), do: design.NewCommand(ctx), phone: observers.MatchMedia(ctx, ds.BelowMD), looked: rx.New(address{view: tilesView}), worked: rx.NewEqual([]studio.StepShown(nil), nil)}
		p.wireWallLoads(ctx)
		p.wireSecondaryLoads(ctx, areas)
		making := func(t *rx.Track) bool { return p.at(t).making() }
		add := widgets.Action{ID: "add", OnClick: p.add, Label: kit.Fn(func(t *rx.Track) string {
			return kit.Msg("web.studio.add." + p.at(t).view).Getter(ctx)(t)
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
				MainWhen: func(t *rx.Track) bool { return p.canEdit(t) && !making(t) },
				More:     p.more(),
				ViewOnly: func(t *rx.Track) bool { return p.tiles.Ready(t) && !p.canEdit(t) },
				// Whoever comes back from a tile goes on at the top.
				Step: func(t *rx.Track) string {
					if making(t) {
						return "making"
					}
					return "tiles"
				},
				Opening: func(t *rx.Track) *design.Opening {
					if making(t) {
						return nil
					}
					return p.opening(ctx, t)
				},
				Tabs:     p.views(ctx),
				TabsWhen: func(t *rx.Track) bool { return !making(t) },
				Body:     p.maker,
			}),
			p.drawer(ctx),
		)
	}
}

func (p *page) wireSecondaryLoads(ctx context.Context, areas Areas) {
	if areas.Pages != nil {
		wantsOwn := func(t *rx.Track) bool {
			now := p.at(t)
			return now.view == pagesView || (now.view == figuresView && now.open != "")
		}
		seenOwn := rx.New(wantsOwn(rx.Untracked()))
		rx.WatchSync(ctx, func(t *rx.Track) {
			if wantsOwn(t) && !seenOwn.Peek() {
				seenOwn.Set(true)
			}
		})
		p.own = design.ReadBy(ctx, seenOwn.Get, func(ctx context.Context, need bool) (pagesResult, error) {
			if !need {
				return pagesResult{}, nil
			}
			list, err := areas.Pages.List(ctx)
			return pagesResult{list: list, loaded: err == nil}, err
		})
	}
	if areas.Workflows != nil {
		wantsFlows := func(t *rx.Track) bool { return p.at(t).view == workflowsView }
		seenFlows := rx.New(wantsFlows(rx.Untracked()))
		rx.WatchSync(ctx, func(t *rx.Track) {
			if wantsFlows(t) && !seenFlows.Peek() {
				seenFlows.Set(true)
			}
		})
		p.flows = design.ReadBy(ctx, seenFlows.Get, func(ctx context.Context, need bool) (flowsResult, error) {
			if !need {
				return flowsResult{}, nil
			}
			got, err := areas.Workflows.Page(ctx)
			return flowsResult{page: got, loaded: err == nil}, err
		})
	}
}

func (p *page) canEdit(t *rx.Track) bool { made, _ := p.tiles.Get(t); return made.CanEdit }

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
func (p *page) views(ctx context.Context) *widgets.TabsOpts {
	chosen := rx.New(p.at(rx.Untracked()).view)
	rx.WatchSync(ctx, func(t *rx.Track) { chosen.Set(p.at(t).view) })
	tab := func(id string, body func(context.Context) h.Node) widgets.Tab {
		return widgets.Tab{ID: id, Label: kit.Msg("web.studio.view." + id), Body: body}
	}
	tabs := []widgets.Tab{tab(tilesView, p.tileView), tab(figuresView, p.figureList)}
	if p.flows != nil {
		tabs = append(tabs, tab(workflowsView, p.flowView))
	}
	if p.own != nil {
		tabs = append(tabs, tab(pagesView, p.pageList))
	}
	return &widgets.TabsOpts{
		Common: kit.Common{ID: "view"}, Label: kit.Msg("web.studio.view"), Value: chosen, PanelInset: widgets.TabPanelInsetNone, Tabs: tabs,
		OnChange: func(view string) {
			p.rc.Navigate(address{view: view}.href(), router.WithReplace(), router.WithScroll(false))
		},
	}
}

// drawer shows what stands beside the page: what a tile can start with, a figure or a form.
func (p *page) drawer(ctx context.Context) h.Node {
	return design.Drawer(ctx, design.DrawerOpts{
		Key:   func(t *rx.Track) string { return p.at(t).drawer() },
		Ready: p.tiles.Ready,
		Close: p.close,
		Title: func(key string) kit.Text {
			switch asked := addressOf(key); {
			case asked.view == pagesView:
				return kit.Msg("web.studio.page.new")
			case asked.view == workflowsView && asked.open == design.OpenNew:
				return kit.Msg("web.studio.flow.new")
			case asked.view == workflowsView && asked.edit != "":
				return kit.Msg("web.studio.flow.edit")
			case asked.view == workflowsView:
				return kit.Msg("web.studio.flow.title")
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
			case asked.view == pagesView && p.own != nil && asked.open == design.OpenNew:
				return p.whoEdits(ctx, p.pageForm)
			case asked.view == workflowsView && p.flows != nil && asked.open == design.OpenNew && asked.from == "":
				return p.flowStarts(ctx)
			case asked.view == workflowsView && p.flows != nil && (asked.open == design.OpenNew || asked.edit != ""):
				return p.flowForm(ctx, asked)
			case asked.view == workflowsView && p.flows != nil:
				return p.flow(ctx, asked)
			case asked.view == pagesView, asked.view == workflowsView:
				return design.Gone(ctx, p.close)
			case asked.view != figuresView:
				return p.whoEdits(ctx, func(ctx context.Context) h.Node { return p.starts(ctx, asked) })
			case asked.open == design.OpenNew || asked.edit != "":
				return p.whoEdits(ctx, func(ctx context.Context) h.Node { return p.figureForm(ctx, asked) })
			default:
				return p.figure(ctx, asked)
			}
		},
	})
}

// whoEdits draws a form for those who may change something, and says why there is none to the others.
func (p *page) whoEdits(ctx context.Context, form func(context.Context) h.Node) h.Node {
	return h.IfElse(p.canEdit, form, p.onlyLooking)
}

// follow is what a drawer shows while the address names it. It slides out as it was.
func follow[T any](ctx context.Context, p *page, data *design.Data[T], asked address) rx.Getter[T] {
	key := asked.drawer()
	return data.Follow(ctx, func(T) bool { return p.at(rx.Untracked()).drawer() == key })
}
