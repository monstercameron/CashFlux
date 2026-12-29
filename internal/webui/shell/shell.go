// SPDX-License-Identifier: MIT

// Package shell is the frame around every page: navigation, notifications and messages. It belongs to the coordinator.
package shell

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/menu"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/pages"
	"github.com/monstercameron/CashFlux/internal/kernel/search"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

var (
	rootStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("min-height: 100dvh; background: var(--fw-bg); color: var(--fw-fg); font-family: var(--fw-font-body); line-height: var(--fw-leading-normal)"))
	}}
	// On the smallest phones the mark, the name and three buttons stand on one line.
	barStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(
			css.Media(ds.BelowMD, css.Decls("--fw-space-nav: var(--fw-space-xs)")),
			css.Media("(max-width: 24rem)", css.Decls("--fw-space-nav: 0; --fw-space-actions: 0; --fw-gutter-site: var(--fw-space-xs); --fw-space-brand: var(--fw-space-2xs)")),
		)
	}}
	barEndStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(
			css.Decls("display: flex; align-items: center; gap: var(--fw-space-xs); padding-inline-end: var(--fw-space-xs)"),
			css.Media("(max-width: 24rem)", css.Decls("gap: 0; flex-shrink: 0; padding-inline-end: var(--fw-space-sm)")),
		)
	}}
	lostStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; grid-template-columns: repeat(auto-fill, minmax(min(9rem, 100%), 1fr)); gap: var(--fw-space-lg)"))
	}}
	lostTitleStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("margin: 0 0 var(--fw-space-xs); font-size: var(--fw-text-base); font-weight: var(--fw-weight-semibold); color: var(--fw-fg-soft)"))
	}}
	lostListStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; gap: var(--fw-space-2xs); margin: 0; padding: 0; list-style: none"))
	}}
	peopleNoteStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("margin: 0 0 var(--fw-space-md); color: var(--fw-fg-soft)"))
	}}
	// The strip that marks an example keeps the distance the parts of a page have.
	exampleStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; flex-direction: column; gap: var(--fw-space-lg)"))
	}}
)

// Areas are the parts of the kernel the shell shows something of.
type Areas struct {
	Household household.API // who is using the app
	Pages     pages.API     // the pages people made themselves
	Settings  settings.API  // the look of the app and which pages the menu has, or nil
	Menu      menu.API      // how the member arranged the menu, or nil
	// Notifications are what the bell lists. Without them it only leads to the page.
	Notifications notifications.API
	// Search are the names of the records. Without it the search has only pages and actions.
	Search search.API
	Gate   settings.Gate // locks CashFlux now, or nil when there is no lock
	// LoadLanguage fetches a non-English language pack before switching. Nil means all packs are embedded.
	LoadLanguage func(ctx context.Context, tag string) error
}

// Frame returns the layout that draws the shell around a page. It needs a design.Runtime in ctx.
func Frame(areas Areas) router.LayoutFunc {
	return func(ctx context.Context, rc *router.Context, outlet h.Node) h.Node {
		i18n.SyncDocumentLang(ctx)
		design.FollowAddress(ctx, rc)
		speak(ctx, areas.Settings, areas.LoadLanguage)
		who, own, look := newPerson(ctx, areas.Household, areas.Settings, areas.Gate), design.Read(ctx, areas.Pages.List), readLook(ctx, areas.Settings)
		news, side := newBell(ctx, areas.Notifications), rx.New(false)
		find := newFinder(ctx, areas.Search, own, look)
		mine := newArranged(ctx, areas.Menu, look)
		closeOnMove(ctx, rc, side, who, news, find)
		// Settings changes it, under the look of the app.
		mode := widgets.NewModeToggle(ctx, widgets.ModeToggleOpts{StorageKey: "cashflux.mode"})
		wide := observers.MatchMedia(ctx, "(min-width: "+ds.Value("--fw-bp-split")+")")
		menu := func(column bool) func(context.Context) h.Node {
			return func(ctx context.Context) h.Node {
				return menuOf(ctx, mine, own, look, column, func() { side.Set(false) })
			}
		}
		return h.Fragment(lookNode(look), h.Div(rootStyle.Sheet(),
			h.Attr("data-app-ready", "true"),
			h.BindHTMLAttr("data-app-ready", rx.Const("true")),
			h.BindHTMLAttr("data-route", func(t *rx.Track) string { return rc.Location(t).Path }),
			h.BindHTMLAttr("data-theme", mode.Mode()), design.OnTheWay(ctx),
			h.BindHTMLAttr("data-paper", func(t *rx.Track) string {
				c, _ := look.Get(t)
				return c.paper(mode.Mode()(t))
			}),
			h.BindAttr("data-area", func(t *rx.Track) string { return string(design.AreaOf(rc.Location(t).Path)) }),
			h.BindAttr("data-large-text", func(t *rx.Track) string {
				c, _ := look.Get(t)
				return strconv.FormatBool(c.Look.Scale >= 150)
			}),
			// Without room for the menu beside the page, the key opens the drawer it is in.
			design.SingleKeyShortcut(ctx, design.KeyPages, func(h.Event) { side.Set(!wide(rx.Untracked())) }, h.SkipEditable()),
			design.SingleKeyShortcut(ctx, design.KeyHelp, func(h.Event) { rc.Navigate("/help?view=keys") }, h.SkipEditable()),
			// These two work while somebody types, too. A Mac has Command where the others have Ctrl.
			h.Shortcut(design.KeyFind, func(h.Event) { find.toggle() }), h.Shortcut("Meta+K", func(h.Event) { find.toggle() }),
			// Alt+1..9 jumps to a pinned favourite or the first nine visible pages (skips fields and open overlays).
			h.OnDocument("keydown", func(e h.Event) {
				if side.Peek() || find.isOpen() || news.open.Peek() || who.open.Peek() || (mine != nil && mine.open.Peek()) {
					return
				}
				idx, ok := digitSlot(e)
				if !ok {
					return
				}
				if target := jumpTarget(mine, own, look, idx); target != "" {
					e.PreventDefault()
					rc.Navigate(target)
				}
			}),
			widgets.AppShell(ctx, widgets.AppShellOpts{
				Fit: widgets.FitWide, MainPadding: new(widgets.PaddingLg),
				Header: func(ctx context.Context) h.Node { return bar(ctx, who, news, find, side, wide) },
				Side:   func(ctx context.Context) h.Node { return h.If(wide, menu(true)) },
				Main: func(ctx context.Context) h.Node {
					return h.Fragment(hiddenNote(ctx, look, areas.Settings), outlet)
				},
				BottomBar: func(ctx context.Context) h.Node { return bottomBar(ctx, look, side) },
			}),
			widgets.Drawer(ctx, widgets.DrawerOpts{Edge: widgets.EdgeStart, SurfaceOpts: widgets.SurfaceOpts{
				Common: kit.Common{ID: "pages"}, Open: side, Title: kit.Msg("web.nav"), Dismissible: true, Body: menu(false),
			}}),
			who.drawer(ctx),
			mine.drawer(ctx),
			find.window(ctx),
			design.Messages(ctx),
		))
	}
}

// closeOnMove closes the shell's overlays whenever the address changes, as a full remount used to do.
func closeOnMove(ctx context.Context, rc *router.Context, side *rx.Signal[bool], who *person, news *bell, find *finder) {
	if rc == nil {
		return
	}
	seen := false
	var last router.Location
	rx.WatchSync(ctx, func(t *rx.Track) {
		now := rc.Location(t)
		if !seen {
			seen, last = true, now
			return
		}
		if now.Path == last.Path && now.RawQuery == last.RawQuery && now.Hash == last.Hash {
			return
		}
		last = now
		side.Set(false)
		who.close()
		news.open.Set(false)
		find.close()
	})
}

// menuOf is the list of pages, beside the page or in the drawer. A group without pages is left out.
func menuOf(ctx context.Context, mine *arranged, own *design.Data[pages.List], look *design.Data[chosen], column bool, onPick func()) h.Node {
	here := design.Whereto(ctx)
	o := design.PageMenuOpts{
		Label: kit.Msg("web.nav"), Column: column, Belongs: func(t *rx.Track) string { return parents[here(t)] },
		Groups: func(t *rx.Track) []design.MenuGroup {
			if groups := mine.groups(t, onPick); groups != nil {
				return groups
			}
			list, _ := own.Get(t)
			c, _ := look.Get(t)
			return slices.DeleteFunc(withOwn(c.shown(navGroups(onPick)), list, onPick), func(g design.MenuGroup) bool { return len(g.Items) == 0 })
		},
	}
	if mine != nil {
		o.OnMove = mine.moveFavourite
		o.More, o.Arrange = mine.commands, func() {
			onPick()
			mine.show(listing)
		}
	}
	return design.PageMenu(ctx, o)
}

func digitSlot(e h.Event) (int, bool) {
	if !e.AltKey() || e.CtrlKey() || e.MetaKey() || e.ShiftKey() || e.IsComposing() || e.TargetEditable() {
		return 0, false
	}
	code := e.Code()
	if len(code) == 6 && strings.HasPrefix(code, "Digit") && code[5] >= '1' && code[5] <= '9' {
		return int(code[5] - '1'), true
	}
	if code == "" {
		if key := e.Key(); len(key) == 1 && key[0] >= '1' && key[0] <= '9' {
			return int(key[0] - '1'), true
		}
	}
	return 0, false
}

func jumpTarget(mine *arranged, own *design.Data[pages.List], look *design.Data[chosen], idx int) string {
	if mine != nil {
		if _, ok := mine.data.Get(rx.Untracked()); ok {
			return mine.jumpPath(rx.Untracked(), idx)
		}
	}
	list, _ := own.Get(rx.Untracked())
	c, _ := look.Get(rx.Untracked())
	var paths []string
	for _, g := range withOwn(c.shown(navGroups(nil)), list, nil) {
		for _, item := range g.Items {
			if strings.HasPrefix(item.Href, "/") && !strings.HasPrefix(item.Href, "//") {
				paths = append(paths, item.Href)
			}
		}
	}
	if idx >= len(paths) {
		return ""
	}
	return paths[idx]
}

func bar(ctx context.Context, who *person, news *bell, find *finder, side *rx.Signal[bool], wide rx.Getter[bool]) h.Node {
	phone := observers.MatchMedia(ctx, ds.BelowMD)
	return widgets.NavBar(ctx, widgets.NavBarOpts{
		Common: kit.Common{Attrs: []h.Item{design.BarHeight(ctx), barStyle.Sheet()}}, Brand: kit.Msg("web.brand"), Sticky: true, Fit: widgets.FitWide,
		Trailing: func(ctx context.Context) h.Node {
			return h.Div(barEndStyle.Sheet(), design.BarEndWidth(ctx),
				// First, because it is known last and as wide as a name: here it moves no other button.
				who.button(ctx, wide),
				// On phones the bottom bar has this button.
				h.If(func(t *rx.Track) bool { return !wide(t) && !phone(t) }, func(ctx context.Context) h.Node {
					return design.Button(ctx, kit.ButtonOpts{
						Common: kit.Common{ID: "all-pages"}, Label: kit.Msg("web.nav.open"), Variant: kit.Ghost,
						Leading: design.IconMore.Draw, OnClick: func() { side.Set(true) },
					})
				}),
				find.button(ctx, wide),
				news.button(ctx),
			)
		},
	})
}

// bottomBar leaves out hidden pages, and leaves out Add when the person cannot edit.
func bottomBar(ctx context.Context, look *design.Data[chosen], side *rx.Signal[bool]) h.Node {
	rc := router.From(ctx)
	rt := design.Use(ctx)
	places := []widgets.BottomBarItem{
		{ID: "dashboard", Label: kit.Msg("web.nav.dashboard"), Leading: design.IconHome.Draw, Href: "/"},
		{ID: "transactions", Label: kit.Msg("web.nav.transactions"), Leading: design.IconTransactions.Draw, Href: "/transactions"},
		{ID: "add", Label: kit.Msg("web.nav.add"), Leading: design.IconAdd.Draw, OnClick: func() { rc.Navigate("/transactions?open=new") }},
		{ID: "budgets", Label: kit.Msg("web.nav.budgets"), Leading: design.IconBudgets.Draw, Href: "/budgets"},
		{ID: "more", Label: kit.Msg("web.more"), Leading: design.IconMore.Draw, Open: side.Get, OnClick: func() { side.Set(!side.Peek()) }},
	}
	type without struct {
		transactions, budgets, home, canEdit bool
	}
	hidden := func(t *rx.Track) without {
		c, _ := look.Get(t)
		if rt.Commits != nil {
			rt.Commits.Get(t)
		}
		canEdit := rt.Kernel == nil || rt.Kernel.Allows(kernel.EditRecords)
		return without{c.hides("transactions"), c.hides("budgets"), rc.Path(t) == "/", canEdit}
	}
	return h.Key(hidden, func(ctx context.Context, state without) h.Node {
		c, _ := look.Get(rx.Untracked())
		items := slices.Clone(places)
		// GoWebFrameWidgets#321: BottomBar trims "/" to "", which matches every page on Werks v1.22.0+.
		items[0].Command = !state.home
		return widgets.BottomBar(ctx, widgets.BottomBarOpts{
			Common: kit.Common{Attrs: []h.Item{h.Data("fits", ""), design.BottomBarHeight(ctx)}}, Label: kit.Msg("web.nav"),
			Items: slices.DeleteFunc(items, func(item widgets.BottomBarItem) bool {
				return c.hides(item.ID) || item.ID == "add" && !state.canEdit
			}),
		})
	})
}

// Missing is the page for an address that leads nowhere, inside the shell like every other. On a
// phone the list of pages is behind a button, so it is here as well.
func Missing(areas Areas) router.PageFunc {
	frame := Frame(areas)
	return func(ctx context.Context, rc *router.Context) h.Node { return frame(ctx, rc, Lost(ctx, rc)) }
}

// Lost is what Missing says, for a place that is inside the shell already.
func Lost(ctx context.Context, _ *router.Context) h.Node {
	return design.Page(ctx, design.PageOpts{
		Title:   kit.Msg("web.missing.title"),
		Main:    &widgets.Action{ID: "home", Label: kit.Msg("web.missing.home"), Href: "/"},
		Opening: rx.Const(&design.Opening{Answer: []design.Sentence{design.Say("web.missing.text")}}),
		Body: func(ctx context.Context) h.Node {
			lists := []h.Item{lostStyle.Sheet()}
			for _, group := range navGroups(nil) {
				if len(group.Items) == 0 {
					continue
				}
				links := []h.Item{lostListStyle.Sheet(), h.Role("list")}
				for _, page := range group.Items {
					links = append(links, h.Li(kit.Link(ctx, kit.LinkOpts{Label: page.Label, Href: page.Href})))
				}
				lists = append(lists, h.Section(h.H2(lostTitleStyle.Sheet(), group.Label.Node(ctx)), h.Ul(links...)))
			}
			return h.Div(lists...)
		},
	})
}

// Soon stands in for a page that has not been rebuilt yet.
func Soon(title kit.Text) router.PageFunc {
	return func(ctx context.Context, _ *router.Context) h.Node {
		return design.Page(ctx, design.PageOpts{Title: title, Body: func(ctx context.Context) h.Node {
			return design.EmptyState(ctx, widgets.EmptyOpts{Title: kit.Msg("web.soon.title"), Text: kit.Msg("web.soon.text"), HeadingLevel: 2})
		}})
	}
}

// Example marks a page that shows made-up records.
func Example(page router.PageFunc) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		return h.Div(exampleStyle.Sheet(),
			design.Banner(ctx, widgets.BannerOpts{Tone: widgets.ToneWarning, Text: kit.Msg("web.example.text")}),
			page(ctx, rc),
		)
	}
}
