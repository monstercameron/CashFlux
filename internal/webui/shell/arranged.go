// SPDX-License-Identifier: MIT

package shell

import (
	"context"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/menu"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

var (
	arrangedStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; flex-direction: column; gap: var(--fw-space-md)"))
	}}
	arrangedEndStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; flex-wrap: wrap; align-items: center; gap: var(--fw-space-xs)"))
	}}
)

// favourites is the group of the marked entries, which the menu begins with.
const favourites = "favourites"

// The views of the drawer in which somebody arranges the menu. Any other is the ID of the group that is
// open in the form.
const (
	listing  = "list"
	addition = "new"
)

// arranged is the menu as the member who is using the app arranged it, and the drawer that does it.
type arranged struct {
	area    menu.API
	data    *design.Data[menu.Menu]
	look    *design.Data[chosen]
	command *design.Command
	// view is what the drawer shows. It stays while the drawer slides out.
	view    *rx.Signal[string]
	open    *rx.Signal[bool]
	mounted *rx.Signal[bool]
	back    wayBack
}

// newArranged returns nil without the area. The menu is then as CashFlux has it.
func newArranged(ctx context.Context, area menu.API, look *design.Data[chosen]) *arranged {
	if area == nil {
		return nil
	}
	return &arranged{area: area, data: design.ReadNow(ctx, area.Menu), look: look, command: design.NewCommand(ctx), view: rx.New(listing), open: rx.New(false), mounted: rx.New(false)}
}

// wayBack leads the keyboard on when a drawer shows its list again. The button that was pressed went with
// the form, and the drawer itself only gives the focus out when it opens.
type wayBack struct{ asked atomic.Bool }

func (w *wayBack) leads(ctx context.Context, to string) h.Item {
	return h.OnMount(func(_ context.Context, list *h.ElRef) {
		if w.asked.Swap(false) {
			rx.After(ctx, 0, func() { list.Find(to).Focus() })
		}
	})
}

func (a *arranged) show(view string) {
	a.view.Set(view)
	a.mounted.Set(true)
	a.open.Set(true)
}

// now is the menu without the pages that the household left out.
func (a *arranged) now(t *rx.Track) (menu.Menu, bool) {
	m, ok := a.data.Get(t)
	if !ok {
		return m, false
	}
	c, _ := a.look.Get(t)
	left := func(all []menu.Entry) []menu.Entry {
		return slices.DeleteFunc(slices.Clone(all), func(e menu.Entry) bool { return e.Page && c.hides(e.ID) })
	}
	m.Favourites, m.Pages, m.Groups = left(m.Favourites), left(m.Pages), slices.Clone(m.Groups)
	for i := range m.Groups {
		m.Groups[i].Entries = left(m.Groups[i].Entries)
	}
	return m, true
}

// groups is the menu for the screen, or nil while it is not known.
func (a *arranged) groups(t *rx.Track, onPick func()) []design.MenuGroup {
	if a == nil {
		return nil
	}
	m, ok := a.now(t)
	if !ok {
		return nil
	}
	var out []design.MenuGroup
	if len(m.Favourites) > 0 {
		marked := design.MenuGroup{ID: favourites, Label: kit.Msg("web.nav.favourites"), Sign: design.FavouriteSign}
		for _, e := range m.Favourites {
			item := itemOf(e, onPick)
			item.ID, item.Hidden = joined(e.Group, e.ID), false
			marked.Items = append(marked.Items, item)
		}
		out = append(out, marked)
	}
	for _, g := range m.Groups {
		group := design.MenuGroup{ID: g.ID, Label: groupName(g), Layout: design.MenuLayout(g.Layout), Hidden: g.Hidden}
		if g.Own {
			group.Sign = design.GroupSign
		}
		for _, e := range g.Entries {
			item := itemOf(e, onPick)
			if g.Own { // a page also stands in its own place
				item.ID = joined(g.ID, e.ID)
			}
			group.Items = append(group.Items, item)
		}
		if len(group.Items) > 0 {
			out = append(out, group)
		}
	}
	return out
}

// joined is the ID in the menu of an entry that is not in its first place.
func joined(group, entry string) string { return group + "." + entry }

func groupName(g menu.Group) kit.Text {
	switch {
	case g.Own:
		return kit.Lit(g.Name)
	case g.ID == "plan":
		return kit.Msg("web.nav.plan.group") // "plan" is also the id of the Fix my finances page
	}
	return kit.Msg("web.nav." + g.ID)
}

func entryName(e menu.Entry) kit.Text {
	if e.Page && !e.Made {
		return kit.Msg("web.nav." + e.ID)
	}
	return kit.Lit(e.Name)
}

func itemOf(e menu.Entry, onPick func()) design.MenuItem {
	item := design.MenuItem{Hidden: e.Hidden, NavItem: widgets.NavItem{ID: e.ID, Label: entryName(e), Href: e.Address, Leading: design.LinkSign, OnClick: onPick}}
	if path := pathOf(e.Address); design.AreaOf(path) != "" {
		item.Leading = design.Sign(path)
	}
	return item
}

// place finds what a line of the menu stands for.
func (m foundMenu) place(group, entry string) (menu.Group, menu.Entry, bool) {
	for _, g := range m.Groups {
		if entry == "" && g.ID == group {
			return g, menu.Entry{}, true
		}
		for _, e := range g.Entries {
			if g.ID == group && (e.ID == entry || joined(g.ID, e.ID) == entry) || group == favourites && joined(g.ID, e.ID) == entry {
				return g, e, true
			}
		}
	}
	return menu.Group{}, menu.Entry{}, false
}

type foundMenu struct{ menu.Menu }

// run saves at once and offers Undo.
func (a *arranged) run(done kit.Text, do func(context.Context) (kernel.Receipt, error)) {
	a.command.Queue(design.RunOpts{Do: do, Done: done})
}

// commands are those of a line in the menu beside the page.
func (a *arranged) commands(group, entry string) []widgets.MenuEntry {
	m, ok := a.now(rx.Untracked())
	if !ok || !m.CanEdit {
		return nil
	}
	g, e, found := foundMenu{m}.place(group, entry)
	if !found {
		return nil
	}
	at := menu.Place{Group: g.ID, Entry: e.ID}
	hidden := g.Hidden
	if e.ID != "" {
		hidden = e.Hidden
	}
	show := widgets.MenuEntry{ID: "hide", Label: kit.Msg("web.menu.do.hide"), OnSelect: func() { a.hide(at, true) }}
	if hidden {
		show = widgets.MenuEntry{ID: "show", Label: kit.Msg("web.menu.do.show"), OnSelect: func() { a.hide(at, false) }}
	}
	out := append([]widgets.MenuEntry{show}, a.further(g, e)...)
	return append(out, widgets.MenuEntry{ID: "rule-all", Separator: true}, widgets.MenuEntry{ID: "all", Label: kit.Msg("web.menu.do.arrange"), OnSelect: func() { a.show(listing) }})
}

// further are the commands beside hiding, which the drawer has a switch for.
func (a *arranged) further(g menu.Group, e menu.Entry) []widgets.MenuEntry {
	at, marked := menu.Place{Group: g.ID, Entry: e.ID}, g.Favourite
	if e.ID != "" {
		marked = e.Favourite
	}
	favourite := widgets.MenuEntry{ID: "favourite", Label: kit.Msg("web.menu.do.favourite"), OnSelect: func() { a.mark(at, true) }}
	if marked {
		favourite = widgets.MenuEntry{ID: "unfavourite", Label: kit.Msg("web.menu.do.unfavourite"), OnSelect: func() { a.mark(at, false) }}
	}
	out := []widgets.MenuEntry{favourite}
	if e.ID != "" {
		return out
	}
	if slices.ContainsFunc(g.Entries, func(e menu.Entry) bool { return e.Hidden }) {
		out = append(out, widgets.MenuEntry{ID: "show-all", Label: kit.Msg("web.menu.do.showAll"), OnSelect: func() {
			a.run(kit.Msg("web.menu.did.showAll"), func(ctx context.Context) (kernel.Receipt, error) { return a.area.ShowAll(ctx, g.ID) })
		}})
	}
	out = append(out, widgets.MenuEntry{ID: "layout", Label: kit.Msg("web.menu.layout"), Heading: true})
	for _, layout := range menu.Layouts() {
		out = append(out, widgets.MenuEntry{ID: "layout-" + string(layout), Label: layoutName(layout), Radio: true, Checked: rx.Const(g.Layout == layout), OnSelect: func() {
			a.run(kit.Msg("web.menu.did.layout"), func(ctx context.Context) (kernel.Receipt, error) { return a.area.Arrange(ctx, g.ID, layout) })
		}})
	}
	if !g.Own {
		return out
	}
	return append(out, widgets.MenuEntry{ID: "rule-own", Separator: true},
		widgets.MenuEntry{ID: "edit", Label: kit.Msg("web.menu.do.edit"), OnSelect: func() { a.show(g.ID) }},
		widgets.MenuEntry{ID: "remove", Label: kit.Msg("web.menu.do.remove"), Tone: widgets.ToneDanger, OnSelect: func() {
			a.run(kit.Msg("web.menu.did.remove"), func(ctx context.Context) (kernel.Receipt, error) { return a.area.RemoveGroup(ctx, g.ID) })
		}})
}

func layoutName(layout menu.Layout) kit.Text {
	if layout == menu.List {
		return kit.Msg("web.menu.layout.list")
	}
	return kit.Msg("web.menu.layout." + string(layout))
}

func (a *arranged) hide(at menu.Place, hidden bool) {
	done := "web.menu.did.show"
	if hidden {
		done = "web.menu.did.hide"
	}
	a.run(kit.Msg(done), func(ctx context.Context) (kernel.Receipt, error) { return a.area.Hide(ctx, at, hidden) })
}

func (a *arranged) mark(at menu.Place, on bool) {
	done := "web.menu.did.unfavourite"
	if on {
		done = "web.menu.did.favourite"
	}
	a.run(kit.Msg(done), func(ctx context.Context) (kernel.Receipt, error) { return a.area.Favourite(ctx, at, on) })
}

// moveFavourite moves a focused favourite link up (-1) or down (+1).
func (a *arranged) moveFavourite(group, entry string, delta int) bool {
	if a == nil || group != favourites || delta == 0 {
		return false
	}
	m, ok := a.now(rx.Untracked())
	if !ok || !m.CanEdit {
		return false
	}
	from := slices.IndexFunc(m.Favourites, func(e menu.Entry) bool { return joined(e.Group, e.ID) == entry })
	to := from + delta
	if from < 0 || to < 0 || to >= len(m.Favourites) {
		return false
	}
	neighbour := joined(m.Favourites[to].Group, m.Favourites[to].ID)
	a.run(kit.Msg("web.menu.did.move"), func(ctx context.Context) (kernel.Receipt, error) {
		return a.area.Move(ctx, menu.Place{Group: favourites, Entry: entry}, neighbour)
	})
	return true
}

// jumpPath returns the internal route for Alt+1..9: pinned favourites first, else visible pages in order.
func (a *arranged) jumpPath(t *rx.Track, idx int) string {
	if a == nil || idx < 0 {
		return ""
	}
	m, ok := a.now(t)
	if !ok {
		return ""
	}
	var paths []string
	add := func(addr string) {
		if strings.HasPrefix(addr, "/") && !strings.HasPrefix(addr, "//") {
			paths = append(paths, addr)
		}
	}
	if len(m.Favourites) > 0 {
		for _, e := range m.Favourites {
			add(e.Address)
		}
	} else {
		for _, g := range m.Groups {
			if g.Hidden {
				continue
			}
			for _, e := range g.Entries {
				if !e.Hidden {
					add(e.Address)
				}
			}
		}
	}
	if idx >= len(paths) {
		return ""
	}
	return paths[idx]
}

// drawer is there from the first time it opens.
func (a *arranged) drawer(ctx context.Context) h.Node {
	if a == nil {
		return h.Fragment()
	}
	language := design.Tongue(ctx)
	return h.If(a.mounted.Get, func(ctx context.Context) h.Node {
		return widgets.Drawer(ctx, widgets.DrawerOpts{Edge: widgets.EdgeEnd, NarrowEdge: widgets.EdgeBottom, Height: widgets.SheetHeightTall, SurfaceOpts: widgets.SurfaceOpts{
			Common: kit.Common{ID: "menu-drawer"}, Open: a.open, Dismissible: true, CloseOnOutside: true,
			Title: kit.Fn(func(t *rx.Track) string {
				language(t)
				switch a.view.Get(t) {
				case listing:
					return i18n.T(ctx, "web.menu.title")
				case addition:
					return i18n.T(ctx, "web.menu.title.new")
				}
				return i18n.T(ctx, "web.menu.title.edit")
			}),
			Body: func(context.Context) h.Node {
				return h.Key(a.view.Get, func(ctx context.Context, view string) h.Node {
					if view == listing {
						return a.list(ctx)
					}
					return h.Div(design.StartInForm(ctx), a.form(ctx, view))
				})
			},
		}})
	})
}

func (a *arranged) parts(ctx context.Context) rx.Getter[[]design.MenuPart] {
	language := design.Tongue(ctx)
	return func(t *rx.Track) []design.MenuPart {
		language(t)
		m, _ := a.now(t)
		var out []design.MenuPart
		for _, g := range m.Groups {
			if len(g.Entries) == 0 {
				continue
			}
			part, hidden := design.MenuPart{ID: g.ID, Title: groupName(g).Resolve(ctx), Shown: !g.Hidden}, 0
			for _, e := range g.Entries {
				entry := design.MenuPart{ID: e.ID, Title: entryName(e).Resolve(ctx), Shown: !e.Hidden}
				if e.Favourite {
					entry.Detail = i18n.T(ctx, "web.menu.favourite")
				}
				if e.Hidden {
					hidden++
				}
				part.Parts = append(part.Parts, entry)
			}
			said := []string{i18n.Plural(ctx, "web.menu.entries", float64(len(g.Entries)))}
			if hidden > 0 {
				said = append(said, i18n.Plural(ctx, "web.menu.hidden", float64(hidden)))
			}
			if g.Favourite {
				said = append(said, i18n.T(ctx, "web.menu.favourite"))
			}
			part.Detail = strings.Join(said, i18n.T(ctx, "web.shell.sep"))
			out = append(out, part)
		}
		return out
	}
}

func (a *arranged) list(ctx context.Context) h.Node {
	can := func(t *rx.Track) bool { m, ok := a.data.Get(t); return ok && m.CanEdit }
	some := func(t *rx.Track) bool { m, _ := a.now(t); return m.Hidden > 0 }
	arranged := func(t *rx.Track) bool { m, _ := a.data.Get(t); return m.Arranged }
	quiet := func(id, label string, there rx.Getter[bool], done string, do func(context.Context) (kernel.Receipt, error)) h.Node {
		return h.If(there, func(ctx context.Context) h.Node {
			return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: id, Size: kit.SizeSm}, Label: kit.Msg(label), Variant: kit.Ghost, Busy: a.command.IsBusy,
				OnClick: func() { a.run(kit.Msg(done), do) }})
		})
	}
	return h.IfElse(can, func(ctx context.Context) h.Node {
		return h.Div(a.back.leads(ctx, "#menu-new"), arrangedStyle.Sheet(), h.P(peopleNoteStyle.Sheet(), kit.Msg("web.menu.text").Node(ctx)),
			design.MenuRows(ctx, design.MenuRowsOpts{
				Parts: a.parts(ctx),
				Show:  func(group, entry string, shown bool) { a.hide(menu.Place{Group: group, Entry: entry}, !shown) },
				Move: func(group, entry, neighbour string) {
					a.run(kit.Msg("web.menu.did.move"), func(ctx context.Context) (kernel.Receipt, error) {
						return a.area.Move(ctx, menu.Place{Group: group, Entry: entry}, neighbour)
					})
				},
				More: func(group, entry string) []widgets.MenuEntry {
					m, _ := a.now(rx.Untracked())
					g, e, _ := foundMenu{m}.place(group, entry)
					return a.further(g, e)
				},
			}),
			h.Div(arrangedEndStyle.Sheet(),
				design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "menu-new", Size: kit.SizeSm}, Label: kit.Msg("web.menu.new"), Variant: kit.Outline, OnClick: func() { a.view.Set(addition) }}),
				quiet("menu-show-all", "web.menu.showAll", some, "web.menu.did.showAll", func(ctx context.Context) (kernel.Receipt, error) { return a.area.ShowAll(ctx, "") }),
				quiet("menu-reset", "web.menu.reset", arranged, "web.menu.did.reset", a.area.Reset),
			))
	}, func(ctx context.Context) h.Node {
		return h.P(peopleNoteStyle.Sheet(), kit.Msg("web.person.locked").Node(ctx))
	})
}
