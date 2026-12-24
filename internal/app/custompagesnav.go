// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/kernel"
	kernelpages "github.com/monstercameron/CashFlux/internal/kernel/pages"
	"github.com/monstercameron/CashFlux/internal/pages"
	"github.com/monstercameron/CashFlux/internal/screens"
	"github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/router"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

// CustomPagesNav renders the rail's "My pages" group: the user's visible custom
// pages in their chosen order (drag to reorder), each navigating to /p/<slug>
// with a per-row menu (rename / hide / delete); a "New page" action that creates
// a page and jumps to it; and a collapsible "Hidden pages" list to bring hidden
// pages back. The kernel's pages area makes every change.
// CustomPagesNavProps threads the sidebar's pin state down, so a custom page can
// be pinned from the section it lives in rather than only by finding it through
// the filter.
type CustomPagesNavProps struct {
	// PinFor reports, for one page path, whether it is pinned, its slot digit,
	// whether the list is full, and the toggle. A nil PinFor renders no pin
	// controls at all.
	PinFor func(path string) (bool, string, bool, func())
}

func CustomPagesNav(props CustomPagesNavProps) uic.Node {
	app := appstate.Default
	if app == nil {
		return Fragment()
	}
	nav := router.UseNavigate()
	current := router.InspectCurrentRoute().Path
	// "My pages" is a collapsible rail section too (C67), keyed "mypages".
	collapsedAtom := uistate.UseCollapsedToolGroups()
	collapsed := collapsedAtom.Get()
	myPagesCollapsed := collapsed["mypages"]
	toggleMyPages := func() {
		next := map[string]bool{}
		for k, v := range collapsed {
			next[k] = v
		}
		next["mypages"] = !myPagesCollapsed
		collapsedAtom.Set(next)
		uistate.PersistCollapsedToolGroups(next)
	}
	// A version counter forces a re-render after a mutation that doesn't itself
	// change the route (rename in place, hide/show).
	version := uic.UseState(0)
	_ = version.Get()
	bump := func() { version.Set(version.Get() + 1) }

	all := app.CustomPages()
	visible := pages.Visible(all)
	var hidden []domain.CustomPage
	for _, p := range pages.Ordered(all) {
		if p.Hidden {
			hidden = append(hidden, p)
		}
	}

	dragSrc := uic.UseState("")
	reorder := func(targetSlug string) {
		src := dragSrc.Get()
		dragSrc.Set("")
		if src == "" || src == targetSlug {
			return
		}
		page, ok := pages.BySlug(all, src)
		neighbour, there := pages.BySlug(all, targetSlug)
		if ok && there && screens.ChangePages(func(ctx context.Context, api kernelpages.API) (kernel.Receipt, error) {
			return api.Move(ctx, page.ID, neighbour.ID)
		}) {
			bump()
		}
	}

	create := func() {
		promptModal(uistate.T("pages.newPrompt"), uistate.T("pages.newDefault"), func(name string) {
			if name == "" {
				return
			}
			pageID := kernel.NewID()
			if !screens.ChangePages(func(ctx context.Context, api kernelpages.API) (kernel.Receipt, error) {
				return api.Add(ctx, kernelpages.Draft{ID: pageID, Name: name})
			}) {
				return
			}
			// bump() re-renders the nav so the new page appears in MY PAGES
			// immediately after navigation (C32 gap #67).
			bump()
			if p, ok := pages.ByID(app.CustomPages(), pageID); ok {
				nav.Navigate(uistate.RoutePath("/p/" + p.Slug))
			}
		})
	}

	rename := func(p domain.CustomPage) {
		promptModal(uistate.T("pages.renamePrompt"), p.Name, func(name string) {
			if name == "" || name == p.Name {
				return
			}
			if !screens.ChangePages(editPage(p.ID, func(d *kernelpages.Draft) { d.Name = name })) {
				return
			}
			// The slug may have changed; if we're viewing this page, follow it.
			if now, ok := pages.ByID(app.CustomPages(), p.ID); ok && current == uistate.RoutePath("/p/"+p.Slug) {
				nav.Navigate(uistate.RoutePath("/p/" + now.Slug))
			}
			bump()
		})
	}

	toggleHide := func(p domain.CustomPage) {
		if screens.ChangePages(editPage(p.ID, func(d *kernelpages.Draft) { d.Hidden = !p.Hidden })) {
			bump()
		}
	}

	del := func(p domain.CustomPage) {
		confirmModal(uistate.T("pages.deleteConfirm"), true, func(ok bool) {
			if !ok {
				return
			}
			if !screens.ChangePages(func(ctx context.Context, api kernelpages.API) (kernel.Receipt, error) { return api.Remove(ctx, p.ID) }) {
				return
			}
			if current == uistate.RoutePath("/p/"+p.Slug) {
				nav.Navigate(uistate.RoutePath("/"))
			} else {
				bump()
			}
		})
	}

	rows := make([]uic.Node, 0, len(visible))
	for _, p := range visible {
		p := p
		slug := p.Slug
		pinned, slot, pinFull, onPin := false, "", false, (func())(nil)
		if props.PinFor != nil {
			pinned, slot, pinFull, onPin = props.PinFor(uistate.RoutePath("/p/" + slug))
		}
		rows = append(rows, uic.CreateElement(customPageRow, customPageRowProps{
			Page:        p,
			Active:      current == uistate.RoutePath("/p/"+slug),
			Pinned:      pinned,
			Slot:        slot,
			PinFull:     pinFull,
			OnPin:       onPin,
			OnRename:    func() { rename(p) },
			OnHide:      func() { toggleHide(p) },
			OnDelete:    func() { del(p) },
			OnDragStart: func() { dragSrc.Set(slug) },
			OnDrop:      func() { reorder(slug) },
		}))
	}

	// "New page" is a non-navigating action, so it's a plain styled row (navItem
	// only navigates) matching the muted nav styling.
	newPage := A(
		css.Class("nav nv cp-new-page", tw.Flex, tw.ItemsCenter, tw.Gap25, tw.Px3, tw.Py2, tw.Rounded4, tw.CursorPointer, tw.TextFaint),
		Title(uistate.T("rail.newPage")),
		OnClick(create),
		ui.Icon(icon.Plus, css.Class(tw.ShrinkO, tw.W4, tw.H4)),
		Span(uistate.T("rail.newPage")),
	)

	// Hidden pages: a small section so hidden pages can be brought back.
	var hiddenSection uic.Node = Fragment()
	if len(hidden) > 0 {
		hrows := make([]uic.Node, 0, len(hidden))
		for _, p := range hidden {
			p := p
			hrows = append(hrows, uic.CreateElement(customPageRow, customPageRowProps{
				Page:     p,
				OnRename: func() { rename(p) },
				OnHide:   func() { toggleHide(p) },
				OnDelete: func() { del(p) },
			}))
		}
		hiddenSection = Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap05),
			railHeader(uistate.T("pages.hiddenSection")),
			hrows,
		)
	}

	// A single root Div (not a bare Fragment) so the section renders inline at its
	// position among the other rail groups; a Fragment of mixed children doesn't
	// preserve sibling order next to the MapKeyed groups.
	body := []any{css.Class("cp-nav-group", tw.Flex, tw.FlexCol, tw.Gap05),
		uic.CreateElement(toolGroupHeader, toolGroupHeaderProps{
			Label: uistate.T("rail.myPages"), Collapsed: myPagesCollapsed, OnToggle: toggleMyPages,
		}),
	}
	if !myPagesCollapsed {
		body = append(body,
			rows, // []ui.Node — flattened into children by the framework
			newPage,
			hiddenSection,
		)
	}
	return Div(body...)
}

// editPage returns the command that changes what the menu can change of a page.
func editPage(id string, change func(*kernelpages.Draft)) func(context.Context, kernelpages.API) (kernel.Receipt, error) {
	return func(ctx context.Context, api kernelpages.API) (kernel.Receipt, error) {
		list, err := api.List(ctx)
		if err != nil {
			return kernel.Receipt{}, err
		}
		for _, row := range list.Pages {
			if row.ID == id {
				edit := kernelpages.Edit{Draft: row.Draft, Stamp: row.Stamp}
				change(&edit.Draft)
				return api.Edit(ctx, edit)
			}
		}
		return kernel.Receipt{}, kernel.ErrNotFound
	}
}

type customPageRowProps struct {
	Page   domain.CustomPage
	Active bool
	// Pinning, threaded from the sidebar: a custom page carries the household's
	// own words and sits in a collapsed section, which makes it one of the most
	// likely things to want within reach.
	Pinned      bool
	Slot        string
	PinFull     bool
	OnPin       func()
	OnRename    func()
	OnHide      func()
	OnDelete    func()
	OnDragStart func()
	OnDrop      func()
}

// customPageRow is one "My pages" entry: a navigating link plus a "⋯" button that
// reveals rename/hide/delete. It's its own component so the menu-toggle and
// click hooks stay stable across the list (the On*-hooks-in-loops rule). The menu
// button is a sibling of the link (not nested), so clicking it doesn't navigate.
func customPageRow(props customPageRowProps) uic.Node {
	open := uic.UseState(false)
	menuID := uic.UseId()
	// WAI-ARIA dismissal for the per-page ⋯ menu: Escape (refocus trigger) + outside
	// pointerdown. This menu had NO dismissal at all (not even a backdrop), so it
	// stayed open until an item was picked. See ui.DismissPopover.
	ui.DismissPopover(open.Get(), menuID, func() { open.Set(false) })
	expanded := "false"
	if open.Get() {
		expanded = "true"
	}
	p := props.Page
	path := uistate.RoutePath("/p/" + p.Slug)

	navBase := tw.Fold(tw.Flex, tw.ItemsCenter, tw.Gap25, tw.Px3, tw.Py2, tw.Rounded4, tw.CursorPointer, tw.MinW0, tw.Flex1)
	cls := "nav nv " + navBase
	if props.Active {
		cls = "nv " + navBase + " " + tw.Fold(tw.BgHex1c, tw.TextFg, tw.FontMedium)
	} else if p.Hidden {
		cls = "nav nv " + navBase + " " + tw.Fold(tw.TextFaint)
	}

	link := A(ClassStr(cls), Title(p.Name), Attr("href", path))
	if props.OnDragStart != nil {
		onStart, onDrop := props.OnDragStart, props.OnDrop
		link = A(ClassStr(cls), Title(p.Name), Attr("href", path),
			Attr("draggable", "true"),
			OnDragStart(func() {
				if onStart != nil {
					onStart()
				}
			}),
			OnDragOver(Prevent(func() {})),
			OnDrop(Prevent(func() {
				if onDrop != nil {
					onDrop()
				}
			})),
			ui.Icon(icon.Page, css.Class(tw.ShrinkO, tw.W4, tw.H4)),
			Span(css.Class(tw.Truncate), p.Name),
		)
	} else {
		link = A(ClassStr(cls), Title(p.Name), Attr("href", path),
			ui.Icon(icon.Page, css.Class(tw.ShrinkO, tw.W4, tw.H4)),
			Span(css.Class(tw.Truncate), p.Name),
		)
	}

	hideLabel := uistate.T("pages.hide")
	if p.Hidden {
		hideLabel = uistate.T("pages.show")
	}

	var menu uic.Node = Fragment()
	if open.Get() {
		menu = Div(css.Class(tw.Absolute, tw.Right1, tw.TopFull, tw.Mt1, tw.Z30, tw.MinW150, tw.Rounded4, tw.Border, tw.BorderLine, tw.BgBase, tw.P1, tw.FontSM, tw.ShadowLg, tw.Flex, tw.FlexCol, tw.Gap05),
			Attr("role", "menu"),
			Button(css.Class(tw.WFull, tw.TextLeft, tw.Px2, tw.Py15, tw.Rounded, tw.HoverBgHover), Type("button"), Attr("role", "menuitem"),
				OnClick(func() { open.Set(false); props.OnRename() }), uistate.T("pages.rename")),
			Button(css.Class(tw.WFull, tw.TextLeft, tw.Px2, tw.Py15, tw.Rounded, tw.HoverBgHover), Type("button"), Attr("role", "menuitem"),
				OnClick(func() { open.Set(false); props.OnHide() }), hideLabel),
			Button(css.Class(tw.WFull, tw.TextLeft, tw.Px2, tw.Py15, tw.Rounded, tw.HoverBgHover, tw.TextDown), Type("button"), Attr("role", "menuitem"),
				OnClick(func() { open.Set(false); props.OnDelete() }), uistate.T("pages.delete")),
		)
	}

	var pin uic.Node = Fragment()
	if props.OnPin != nil {
		pinLabel := uistate.T("rail.pinAdd", props.Page.Name)
		if props.Pinned {
			pinLabel = uistate.T("rail.pinRemove", props.Page.Name)
		} else if props.PinFull {
			// Full asks which slot to give up; it does not refuse.
			pinLabel = uistate.T("rail.pinFullAria", props.Page.Name)
		}
		pinCls := "nav-pin"
		glyph := icon.Star
		if props.Pinned {
			pinCls += " is-pinned"
			glyph = icon.StarFilled
		}
		onPin := props.OnPin
		pinArgs := []any{
			ClassStr(pinCls), Type("button"),
			Attr("data-testid", "nav-pin-"+uistate.RoutePath("/p/"+props.Page.Slug)),
			Attr("aria-pressed", boolAttr(props.Pinned)),
			Attr("aria-label", pinLabel), Title(pinLabel),
			OnClick(Prevent(func() { onPin() })),
			ui.Icon(glyph, ClassStr(tw.Fold(tw.W35, tw.H35, tw.ShrinkO))),
		}
		pin = Button(pinArgs...)
	}
	return Div(css.Class("nav-row "+tw.Fold(tw.Relative, tw.Flex, tw.ItemsCenter)), Attr("id", menuID),
		link,
		pin,
		Button(css.Class("rail-section cp-row-more", tw.ShrinkO, tw.Px15, tw.Py1, tw.TextFaint, tw.HoverTextFg), Type("button"),
			// Named after the page it belongs to. Every one of these used to be
			// "Page options" and nothing else, so a screen reader reached three
			// identical controls with no way to tell which page each governed —
			// and title alone is a weak accessible name besides.
			Attr("aria-label", uistate.T("pages.menuFor", props.Page.Name)),
			Title(uistate.T("pages.menu")), Attr("aria-haspopup", "menu"), Attr("aria-expanded", expanded),
			OnClick(func() { open.Set(!open.Get()) }), ui.Icon(icon.MoreH, css.Class(tw.W4, tw.H4))),
		menu,
	)
}
