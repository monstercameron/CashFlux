// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/a11y"
	"github.com/monstercameron/GoWebFrameWerks/anim"
	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/storage"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
	"github.com/monstercameron/GoWebFrameWidgets/widgets/glyph"
)

// PageMenuOpts are the pages of the app and how their list stands on the screen.
type PageMenuOpts struct {
	Label  kit.Text
	Groups rx.Getter[[]widgets.NavGroup] // each group and each entry has an ID of its own
	// Belongs is the ID of the entry the page on the screen belongs to when it has none itself.
	Belongs rx.Getter[string]
	// Column is a menu beside the page. It can be narrowed to its signs. Without it the menu fills the
	// drawer it is in.
	Column bool
}

// menuKept is what this browser remembers of the menu.
type menuKept struct {
	Folded []string `json:"folded,omitempty"` // the groups that are closed
	Slim   bool     `json:"slim,omitempty"`
}

type pageMenu struct {
	o PageMenuOpts
	// here is the path of the current page, or of the one that was just asked for.
	here  rx.Getter[string]
	rc    *router.Context
	kept  *storage.StoredSignal[menuKept]
	typed *rx.Signal[string]
	// opened is true while a narrow menu is wide for a search.
	opened *rx.Signal[bool]
	frame  *h.ElRef
	topRef *h.ElRef

	slimVal    *rx.Memo[bool]
	soughtVal  *rx.Memo[string]
	firstVal   *rx.Memo[string]
	firstSel   *rx.Selector[string]
	hereSel    *rx.Selector[string]
	belongsSel *rx.Selector[string]
	pathSel    *rx.Selector[string]
}

// PageMenu is the list of pages: a search, groups that fold, and the current page marked. A closed group
// still shows the current page. Stands in for monstercameron/GoWebFrameWidgets#303.
func PageMenu(ctx context.Context, o PageMenuOpts) h.Node {
	m := newPageMenu(ctx, o)
	still := anim.MotionPreference(ctx)
	var list h.Node
	if o.Column {
		list = h.IfElse(m.slim, func(ctx context.Context) h.Node { return m.groups(ctx, true) }, func(ctx context.Context) h.Node { return m.groups(ctx, false) })
	} else {
		list = m.groups(ctx, false)
	}
	return h.Nav(menuStyle.Sheet(), h.Data("rail", ""), h.Data("column", strconv.FormatBool(o.Column)), h.Ref(m.frame), o.Label.Attr(ctx, "aria-label"),
		h.BindAttr("data-slim", func(t *rx.Track) string { return strconv.FormatBool(m.slim(t)) }),
		h.BindAttr("data-instant", func(t *rx.Track) string { return strconv.FormatBool(still(t) || m.sought(t) != "") }),
		SlidingMark(ctx, m.here),
		h.Shortcut(KeyPages, func(e h.Event) { e.PreventDefault(); m.search(ctx) }, h.SkipEditable()),
		m.keepInSight(ctx),
		m.top(ctx),
		list,
		h.P(menuNoneStyle.Sheet(), h.Aria("live", "polite"), h.Text(func(t *rx.Track) string {
			if m.sought(t) == "" || m.firstVal.Get(t) != "" {
				return ""
			}
			return i18n.T(ctx, "web.menu.none", i18n.Str("text", strings.TrimSpace(m.typed.Get(t))))
		})),
	)
}

func newPageMenu(ctx context.Context, o PageMenuOpts) *pageMenu {
	m := &pageMenu{
		o: o, here: Whereto(ctx), rc: router.From(ctx), kept: storage.LocalSignal(ctx, "cashflux.menu", menuKept{}),
		typed: rx.New(""), opened: rx.New(false), frame: &h.ElRef{}, topRef: &h.ElRef{},
	}
	if o.Column {
		m.slimVal = rx.NewMemo(ctx, func(t *rx.Track) bool { return m.kept.Get(t).Slim && !m.opened.Get(t) })
	}
	m.soughtVal = rx.NewMemo(ctx, func(t *rx.Track) string { return strings.ToLower(strings.TrimSpace(m.typed.Get(t))) })
	m.firstVal = rx.NewMemo(ctx, func(t *rx.Track) string { return m.findFirst(ctx, t) })
	m.firstSel = rx.NewSelector(ctx, m.firstVal.Get)
	m.hereSel = rx.NewSelector(ctx, m.here)
	if o.Belongs != nil {
		m.belongsSel = rx.NewSelector(ctx, o.Belongs)
	}
	if m.rc != nil {
		m.pathSel = rx.NewSelector(ctx, m.rc.Path)
	}
	return m
}

// keepInSight scrolls the column to the current page when that is out of sight: at the start, on another page
// and after the menu became narrow or wide. Deferred past paint so route mounts do not force synchronous layout.
func (m *pageMenu) keepInSight(ctx context.Context) h.Item {
	if !m.o.Column {
		return h.Group()
	}
	var cancel func()
	rx.WatchSync(ctx, func(t *rx.Track) {
		_, _ = m.here(t), m.slim(t)
		if cancel != nil {
			cancel()
		}
		cancel = rx.After(ctx, 0, func() {
			here := m.frame.Find(`[data-here="true"]`)
			if !here.IsConnected() || !m.topRef.IsConnected() {
				return
			}
			column, entry, covered := m.frame.BoundingRect(), here.BoundingRect(), m.topRef.BoundingRect().Height
			if from := entry.Top - column.Top; from < covered || from+entry.Height > column.Height {
				m.frame.SetScrollTop(m.frame.ScrollTop() + from - column.Height/2)
			}
		})
	})
	return h.Group()
}

func (m *pageMenu) slim(t *rx.Track) bool {
	return m.slimVal != nil && m.slimVal.Get(t)
}

// sought is what somebody looks for, or nothing.
func (m *pageMenu) sought(t *rx.Track) string {
	return m.soughtVal.Get(t)
}

func (m *pageMenu) folded(t *rx.Track, group string) bool {
	return slices.Contains(m.kept.Get(t).Folded, group)
}

func (m *pageMenu) current(t *rx.Track, id, href string) bool {
	if m.hereSel.IsSelected(t, href) {
		return true
	}
	return m.belongsSel != nil && m.belongsSel.IsSelected(t, id)
}

func (m *pageMenu) matches(ctx context.Context, t *rx.Track, item widgets.NavItem) bool {
	return strings.Contains(strings.ToLower(item.Label.Getter(ctx)(t)), m.sought(t))
}

// findFirst is the ID of the first entry that was found, which Enter opens.
func (m *pageMenu) findFirst(ctx context.Context, t *rx.Track) string {
	if m.sought(t) == "" {
		return ""
	}
	for _, group := range m.o.Groups(t) {
		for _, item := range group.Items {
			if m.matches(ctx, t, item) {
				return item.ID
			}
		}
	}
	return ""
}

func (m *pageMenu) goFirst() {
	want := m.firstVal.Peek()
	for _, group := range m.o.Groups(rx.Untracked()) {
		for _, item := range group.Items {
			if want != "" && item.ID == want {
				m.rc.Navigate(item.Href)
				m.picked(item)
				return
			}
		}
	}
}

// picked puts the menu back as it was before the search.
func (m *pageMenu) picked(item widgets.NavItem) {
	m.typed.Set("")
	m.opened.Set(false)
	if item.OnClick != nil {
		item.OnClick()
	}
}

// search puts the cursor into the field, for which a narrow menu opens.
func (m *pageMenu) search(ctx context.Context) {
	m.opened.Set(m.kept.Peek().Slim)
	rx.AfterCommit(ctx, func() { m.frame.Find("input").Focus() })
}

func (m *pageMenu) narrow() {
	now := m.kept.Peek()
	now.Slim = !m.slim(rx.Untracked())
	m.typed.Set("")
	m.opened.Set(false)
	m.kept.Set(now)
}

func (m *pageMenu) fold(group string, want bool) {
	now := m.kept.Peek()
	now.Folded = slices.DeleteFunc(slices.Clone(now.Folded), func(id string) bool { return id == group })
	if want {
		now.Folded = append(now.Folded, group)
	}
	m.kept.Set(now)
}

func (m *pageMenu) top(ctx context.Context) h.Node {
	items := []h.Item{menuTopStyle.Sheet(), h.Data("menu-top", ""), h.Ref(m.topRef)}
	if m.o.Column {
		items = append(items,
			h.IfElse(m.slim, func(ctx context.Context) h.Node {
				return m.sign(ctx, "menu-search", lens, kit.Msg("web.menu.search"), func() { m.search(ctx) })
			}, m.field),
			m.sign(ctx, "menu-narrow", func(context.Context) h.Node { return picColumn.draw(glyph.AnimSpecial, glyph.OnHover) }, kit.Fn(func(t *rx.Track) string {
				if m.slim(t) {
					return i18n.T(ctx, "web.menu.wide")
				}
				return i18n.T(ctx, "web.menu.narrow")
			}), m.narrow),
		)
	} else {
		items = append(items, m.field(ctx))
	}
	return h.Div(items...)
}

func lens(ctx context.Context) h.Node {
	return glyph.Glyph(ctx, glyph.Opts{Symbol: glyph.Search, Decorative: true, Inline: true, Anim: glyph.AnimSpecial, Trigger: glyph.OnHover})
}

func (m *pageMenu) field(ctx context.Context) h.Node {
	return h.Div(menuFieldStyle.Sheet(), h.Span(menuFindStyle.Sheet(), h.Aria("hidden", "true"), lens(ctx)), kit.SearchField(ctx, kit.SearchFieldOpts{
		Common: kit.Common{ID: "menu-find", Size: kit.SizeSm, AriaLabel: kit.Msg("web.menu.search"), Attrs: []h.Item{
			h.OnKeyDown(func(e h.Event) {
				switch {
				case e.Key() == "Escape" && m.typed.Peek() == "":
					m.opened.Set(false)
				case e.Key() == "ArrowDown" && m.firstVal.Peek() != "":
					e.PreventDefault()
					m.frame.Find(`[data-first="true"] a`).Focus()
				}
			}),
		}},
		Placeholder: kit.Msg("web.menu.find"), Value: m.typed, Clearable: true,
		OnSearchReason: func(_ string, why kit.SearchTrigger) {
			if why == kit.SearchEnter {
				m.goFirst()
			}
		},
	}))
}

// sign is a button without words, which says what it does when one points at it.
func (m *pageMenu) sign(ctx context.Context, id string, icon func(context.Context) h.Node, does kit.Text, press func()) h.Node {
	// A tooltip of Widgets would stay after the click, because the button keeps the focus.
	return Button(ctx, kit.ButtonOpts{
		Common:   kit.Common{ID: id, Size: kit.SizeSm, AriaLabel: does, Attrs: []h.Item{h.Data("menu-button", ""), does.Attr(ctx, "title")}},
		IconOnly: true, Variant: kit.Ghost, Leading: icon, OnClick: press,
	})
}

func (m *pageMenu) groups(ctx context.Context, slim bool) h.Node {
	sameGroup := func(a, b widgets.NavGroup) bool { return navGroupEqual(ctx, a, b) }
	return h.ForSlice(m.o.Groups, func(g widgets.NavGroup) string { return g.ID }, sameGroup, func(ctx context.Context, g rx.Read[widgets.NavGroup], idx rx.Read[int]) h.Node {
		return m.group(ctx, g, slim)
	})
}

func (m *pageMenu) group(ctx context.Context, group rx.Read[widgets.NavGroup], slim bool) h.Node {
	id := group.Peek().ID
	name := group.Peek().Label
	lines := kit.Common{}.ElementID(ctx, "menu-"+id)
	closed := rx.NewMemo(ctx, func(t *rx.Track) bool { return m.folded(t, id) })
	fold := func(want bool) { m.fold(id, want) }
	seen := func(t *rx.Track) bool {
		if m.sought(t) == "" {
			return len(group.Get(t).Items) > 0
		}
		return slices.ContainsFunc(group.Get(t).Items, func(item widgets.NavItem) bool { return m.matches(ctx, t, item) })
	}
	sameItem := func(a, b widgets.NavItem) bool { return navItemEqual(ctx, a, b) }
	return h.Div(menuGroupStyle.Sheet(), h.BindAttr("data-shown", func(t *rx.Track) string { return strconv.FormatBool(seen(t)) }),
		h.BindAttr("data-folded", func(t *rx.Track) string {
			return strconv.FormatBool(closed.Get(t) && m.sought(t) == "")
		}),
		h.Button(menuHeadStyle.Sheet(), h.Type("button"), h.ID(lines+"-fold"), h.Aria("controls", lines), name.Attr(ctx, "aria-label"), name.Attr(ctx, "title"),
			h.BindAttr("aria-expanded", func(t *rx.Track) string { return strconv.FormatBool(!closed.Get(t) || m.sought(t) != "") }),
			h.OnClick(func(h.Event) { fold(!closed.Peek()) }), arrowKeys(func() bool { return closed.Peek() }, fold),
			areaSign(ctx, Area(id)), h.Span(menuWordsStyle.Sheet(), name.Node(ctx)), h.Span(menuArrowStyle.Sheet(), IconChevron.Draw(ctx))),
		h.Ul(menuListStyle.Sheet(), h.ID(lines), h.Role("list"), name.Attr(ctx, "aria-label"),
			h.ForSlice(func(t *rx.Track) []widgets.NavItem { return group.Get(t).Items }, func(item widgets.NavItem) string { return item.ID + "\x00" + item.Href }, sameItem,
				func(ctx context.Context, item rx.Read[widgets.NavItem], _ rx.Read[int]) h.Node {
					first := item.Peek()
					return h.Li(menuLineStyle.Sheet(),
						h.BindAttr("data-shown", func(t *rx.Track) string {
							if m.sought(t) != "" {
								return strconv.FormatBool(m.matches(ctx, t, item.Get(t)))
							}
							if !closed.Get(t) {
								return "true"
							}
							return strconv.FormatBool(m.current(t, first.ID, first.Href))
						}),
						h.BindAttr("data-first", func(t *rx.Track) string { return strconv.FormatBool(m.firstSel.IsSelected(t, first.ID)) }),
						h.Div(menuFoldStyle.Sheet(), m.entry(ctx, item, slim)))
				})))
}

// entry is the link to a page. In a narrow menu it is a sign that says its name when one points at it.
func (m *pageMenu) entry(ctx context.Context, item rx.Read[widgets.NavItem], slim bool) h.Node {
	first := item.Peek()
	name := first.Label
	if _, lit := first.Label.Literal(); lit {
		name = kit.Fn(func(t *rx.Track) string { return item.Get(t).Label.Getter(ctx)(t) })
	}
	link := func(ctx context.Context, attrs []h.Item) h.Node {
		words := []h.Item{menuNameStyle.Sheet(), name.Node(ctx)}
		if slim {
			words = append(words, ds.SrOnly)
		}
		aItems := make([]h.Item, 0, len(attrs)+8)
		aItems = append(aItems, h.Href(first.Href))
		if m.pathSel != nil {
			aItems = append(aItems, h.BindAttr("aria-current", func(t *rx.Track) string {
				if m.pathSel.IsSelected(t, first.Href) {
					return "page"
				}
				return ""
			}))
		}
		aItems = append(aItems, attrs...)
		aItems = append(aItems, menuEntryStyle.Sheet(), h.Data("nav-item", first.ID),
			h.BindAttr("data-here", func(t *rx.Track) string { return strconv.FormatBool(m.current(t, first.ID, first.Href)) }),
			h.Span(menuSignStyle.Sheet(), h.Aria("hidden", "true"), first.Leading(ctx)), h.Span(words...),
			h.On("click", func(ev h.Event) {
				if m.rc != nil && !ev.DefaultPrevented() && !ev.CtrlKey() && !ev.MetaKey() && !ev.ShiftKey() && !ev.AltKey() && ev.Button() == 0 {
					ev.PreventDefault()
					m.rc.Navigate(first.Href)
				}
				m.picked(item.Peek())
			}),
		)
		return h.A(aItems...)
	}
	if !slim {
		return link(ctx, nil)
	}
	return widgets.Tooltip(ctx, widgets.TooltipOpts{Common: kit.Common{ID: "menu-" + first.ID}, Text: name, Placement: a11y.Right, For: link})
}

func navGroupEqual(ctx context.Context, a, b widgets.NavGroup) bool {
	if a.ID != b.ID || len(a.Items) != len(b.Items) || !navTextEqual(ctx, a.Label, b.Label) {
		return false
	}
	for i := range a.Items {
		if !navItemEqual(ctx, a.Items[i], b.Items[i]) {
			return false
		}
	}
	return true
}

func navItemEqual(ctx context.Context, a, b widgets.NavItem) bool {
	return a.ID == b.ID && a.Href == b.Href && navTextEqual(ctx, a.Label, b.Label)
}

func navTextEqual(ctx context.Context, a, b kit.Text) bool {
	al, aok := a.Literal()
	bl, bok := b.Literal()
	if aok || bok {
		return aok && bok && al == bl
	}
	return a.Resolve(ctx) == b.Resolve(ctx)
}

// The signs of the menu, beside their words and alone. There is no token for the size of a sign that does not
// follow the text beside it.
const menuSign, menuSignSlim = "1.25rem", "1.5rem"

// Everything in the menu stands on one grid. Each line is as high as the search (--menu-tall), all signs
// stand below each other and below the mark of the app, and so do the words, and what is at the end.
var (
	menuStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("--menu-side: 0px; --menu-sign: "+menuSign+"; --menu-tall: var(--fw-control-icon-sm); --menu-entry: 0 var(--fw-space-xs); box-sizing: border-box; display: flex; flex-direction: column; gap: var(--fw-space-sm); flex: none; min-width: 0; color: var(--fw-fg)"),
			css.AttrSel(`[data-column="true"]`, css.Decls("--menu-side: var(--fw-space-sm); --menu-top: sticky; --menu-above: var(--fw-space-sm); --menu-ground: var(--fw-bg); --menu-edge: var(--fw-line-subtle); position: sticky; top: var(--fw-size-bar); align-self: flex-start; width: var(--fw-size-nav-rail); height: calc(var(--fw-size-viewport) - var(--fw-size-bar)); overflow-y: auto; padding: 0 var(--menu-side) var(--fw-space-md); border-inline-end: var(--fw-line-subtle)"),
				css.Media(ds.Short, css.Decls("position: static; height: auto"))),
			css.AttrSel(`[data-slim="true"]`, css.Decls("--menu-side: var(--fw-space-2xs); --menu-sign: "+menuSignSlim+"; --menu-way: column; --menu-place: center; --menu-entry: 0 var(--fw-border-width-accent) 0 0; --menu-gap: 0px; --menu-tall: var(--fw-control-icon); scrollbar-width: none; --menu-words: none; width: var(--fw-size-nav-rail-slim); gap: var(--fw-space-xs)")),
			css.AttrSel(`[data-instant="true"]`, css.Decls("--menu-time: 0s")))
	}}
	// The search stays in sight above a long list.
	menuTopStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: var(--menu-top, static); inset-block-start: 0; z-index: 1; display: flex; flex-direction: var(--menu-way, row); align-items: center; gap: var(--menu-gap, var(--fw-space-2xs)); margin-inline: calc(-1 * var(--menu-side)); padding: var(--menu-above, 0px) var(--menu-side) var(--fw-space-sm); background: var(--menu-ground, transparent); border-block-end: var(--menu-edge, none)"))
	}}
	menuFieldStyle = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("position: relative; flex: 1; min-width: 0")) }}
	menuFindStyle  = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; z-index: 1; inset-block: 0; inset-inline-start: calc(var(--fw-border-width-accent) + var(--fw-space-xs)); display: inline-flex; align-items: center; color: var(--fw-muted); pointer-events: none"))
	}}
	menuGroupStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; flex-direction: column; min-width: 0"),
			// Closed groups stand closer together, as the lines of one list.
			css.AttrSel(`[data-folded="true"]`, css.Decls("margin-block-end: calc(-1 * var(--fw-space-xs))")),
			css.AttrSel(`[data-shown="false"]`, css.Decls("display: none")))
	}}
	menuHeadStyle = ds.Lazy{Build: func() css.Sheet {
		// Its sign stands on one line with the signs of the pages. It has the ink of its area while it is
		// closed and stands for all of them.
		return css.Style(css.Decls("--turn: 0deg; box-sizing: border-box; display: flex; align-items: center; justify-content: var(--menu-place, flex-start); gap: var(--fw-space-sm); min-block-size: var(--menu-tall); margin: 0; padding: var(--menu-entry); border: 0 solid transparent; border-inline-start-width: var(--fw-border-width-accent); background: none; font: inherit; font-size: var(--fw-text-xs); font-weight: var(--fw-weight-semibold); text-align: start; color: var(--fw-muted); cursor: pointer"),
			css.AttrSel(`[aria-expanded="true"]`, css.Decls("--turn: 90deg; --menu-quiet: currentColor")),
			css.Media("(hover: hover)", css.Hover(css.Decls("background: var(--fw-subtle-hover); color: var(--fw-fg)"))), ds.FocusRing, ds.Touch())
	}}
	menuWordsStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: var(--menu-words, block); flex: 1; min-width: 0"))
	}}
	menuArrowStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: var(--menu-words, inline-flex); flex: none; justify-content: center; inline-size: var(--menu-sign)"), css.Transform("rotate(var(--turn))"),
			css.Media("(prefers-reduced-motion: no-preference)", css.Transition("transform var(--menu-time, var(--fw-duration-fast)) var(--fw-ease)")))
	}}
	menuListStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("min-width: 0; margin: 0; padding: 0; list-style: none"))
	}}
	// An entry that is not shown folds to nothing. Then it cannot have the focus and is not read out.
	menuLineStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr); grid-template-rows: 1fr"),
			css.AttrSel(`[data-shown="false"]`, css.Decls("grid-template-rows: 0fr; visibility: hidden")),
			css.AttrSel(`[data-first="true"]`, css.Decls("background: var(--fw-subtle-hover)")),
			css.Media("(prefers-reduced-motion: no-preference)", css.Transition("grid-template-rows var(--menu-time, var(--fw-duration-fast)) var(--fw-ease), visibility var(--menu-time, var(--fw-duration-fast))")))
	}}
	// Its room folds around it: the entry itself would keep its padding.
	menuFoldStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("min-width: 0; min-height: 0; overflow: clip"), css.RawDecl("overflow-clip-margin", "var(--fw-space-2xs)"))
	}}
	menuEntryStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("box-sizing: border-box; display: flex; align-items: center; justify-content: var(--menu-place, flex-start); gap: var(--fw-space-sm); width: 100%; min-width: 0; min-block-size: var(--menu-tall); padding: var(--menu-entry); border-inline-start: var(--fw-border-width-accent) solid transparent; font-size: var(--fw-text-base); text-decoration: none; color: var(--fw-fg-soft)"),
			css.Media("(hover: hover)", css.Hover(css.Decls("background: var(--fw-subtle-hover); color: var(--fw-fg)"))),
			css.AttrSel(`[data-here="true"]`, css.Decls("color: var(--fw-fg); font-weight: var(--fw-weight-semibold); border-inline-start-color: var(--fw-bar-accent); background: var(--fw-surface)")),
			ds.FocusRing, ds.Touch())
	}}
	menuSignStyle = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("display: inline-flex; flex: none; align-items: center")) }}
	menuNameStyle = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("flex: 1; min-width: 0; overflow-wrap: break-word")) }}
	menuNoneStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("margin: 0; padding-inline: var(--fw-space-xs); font-size: var(--fw-text-sm); color: var(--fw-muted); overflow-wrap: anywhere"))
	}}
)
