// SPDX-License-Identifier: MIT

// Package shell is the frame around every page: navigation, notifications, messages and the
// colour mode. It belongs to the coordinator.
package shell

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/stopgap"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

var (
	rootStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("min-height: 100dvh; background: var(--fw-bg); color: var(--fw-fg); font-family: var(--fw-font-body); line-height: var(--fw-leading-normal)"))
	}}
	// NavRail marks the current page in the colour for things that went wrong:
	// monstercameron/GoWebFrameWidgets#194.
	railStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("--fw-red: var(--fw-blue)"))
	}}
	barEndStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; align-items: center; gap: var(--fw-space-xs)"))
	}}
)

// Frame returns the layout that draws the shell around a page. It needs a design.Runtime in ctx.
func Frame() router.LayoutFunc {
	return func(ctx context.Context, _ *router.Context, outlet h.Node) h.Node {
		i18n.SyncDocumentLang(ctx)
		side := rx.New(false)
		mode := widgets.NewModeToggle(ctx, widgets.ModeToggleOpts{Common: kit.Common{ID: "colour-mode", Size: kit.SizeSm}})
		wide := observers.MatchMedia(ctx, "(min-width: "+ds.Value("--fw-bp-split")+")")
		rail := func(ctx context.Context) h.Node { return railOf(ctx, mode, func() { side.Set(false) }) }
		return h.Div(rootStyle.Sheet(), h.BindHTMLAttr("data-theme", mode.Mode()),
			widgets.AppShell(ctx, widgets.AppShellOpts{
				Fit:    widgets.FitWide,
				Header: func(ctx context.Context) h.Node { return bar(ctx, side, wide) },
				Side:   func(ctx context.Context) h.Node { return h.If(wide, rail) },
				Main:   func(ctx context.Context) h.Node { return h.Div(stopgap.BottomBarSpace(), outlet) },
			}),
			// AppShell's own drawer puts its button on a line of its own below the header:
			// monstercameron/GoWebFrameWidgets#193.
			widgets.Drawer(ctx, widgets.DrawerOpts{Edge: widgets.EdgeStart, SurfaceOpts: widgets.SurfaceOpts{
				Common: kit.Common{ID: "pages"}, Open: side, Title: kit.Msg("web.nav"), Dismissible: true, Body: rail,
			}}),
			bottomBar(ctx, side),
			design.Use(ctx).Toasts.Node(ctx),
		)
	}
}

// railOf is the list of pages, with the colour mode at its end.
func railOf(ctx context.Context, mode *widgets.ModeToggle, onPick func()) h.Node {
	return h.Div(railStyle.Sheet(), widgets.NavRail(ctx, widgets.NavRailOpts{
		Label: kit.Msg("web.nav"), Groups: navGroups(onPick), Footer: mode.Node,
	}))
}

func bar(ctx context.Context, side *rx.Signal[bool], wide rx.Getter[bool]) h.Node {
	phone := observers.MatchMedia(ctx, ds.BelowMD)
	return widgets.NavBar(ctx, widgets.NavBarOpts{
		Brand: kit.Msg("web.brand"), Sticky: true, Fit: widgets.FitWide,
		Trailing: func(ctx context.Context) h.Node {
			return h.Div(barEndStyle.Sheet(),
				// On phones the bottom bar has this button.
				h.If(func(t *rx.Track) bool { return !wide(t) && !phone(t) }, func(ctx context.Context) h.Node {
					return kit.Button(ctx, kit.ButtonOpts{
						Common: kit.Common{ID: "all-pages"}, Label: kit.Msg("web.nav.open"), Variant: kit.Ghost,
						Leading: design.IconMore.Draw, OnClick: func() { side.Set(true) },
					})
				}),
				kit.Button(ctx, kit.ButtonOpts{
					Common: kit.Common{ID: "notifications", AriaLabel: kit.Msg("web.nav.notifications")}, IconOnly: true,
					Variant: kit.Ghost, Leading: design.IconBell.Draw, Href: "/notifications",
				}),
			)
		},
	})
}

func bottomBar(ctx context.Context, side *rx.Signal[bool]) h.Node {
	return stopgap.BottomBar(ctx, stopgap.BottomBarOpts{
		Label: kit.Msg("web.nav"),
		Items: []stopgap.BottomBarItem{
			{ID: "home", Label: kit.Msg("web.nav.dashboard"), Icon: design.IconHome.Draw, Href: "/"},
			{ID: "transactions", Label: kit.Msg("web.nav.transactions"), Icon: design.IconTransactions.Draw, Href: "/transactions"},
			{ID: "add", Label: kit.Msg("web.nav.add"), Icon: design.IconAdd.Draw, Href: "/transactions?open=new"},
			{ID: "budgets", Label: kit.Msg("web.nav.budgets"), Icon: design.IconBudgets.Draw, Href: "/budgets"},
			{ID: "more", Label: kit.Msg("web.more"), Icon: design.IconMore.Draw, Open: side.Get, OnClick: func() { side.Set(!side.Peek()) }},
		},
	})
}

// Missing is the page for an address that leads nowhere.
func Missing(ctx context.Context, _ *router.Context) h.Node {
	return widgets.EmptyState(ctx, widgets.EmptyOpts{
		Title: kit.Msg("web.missing.title"), Text: kit.Msg("web.missing.text"), HeadingLevel: 1,
		Actions: []widgets.Action{{ID: "home", Label: kit.Msg("web.missing.home"), Href: "/"}},
	})
}

// Soon stands in for a page that has not been rebuilt yet.
func Soon(title kit.Text) router.PageFunc {
	return func(ctx context.Context, _ *router.Context) h.Node {
		return design.Page(ctx, design.PageOpts{Title: title, Body: func(ctx context.Context) h.Node {
			return widgets.EmptyState(ctx, widgets.EmptyOpts{Title: kit.Msg("web.soon.title"), Text: kit.Msg("web.soon.text"), HeadingLevel: 2})
		}})
	}
}
