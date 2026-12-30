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
	Groups rx.Getter[[]MenuGroup] // each group and each entry has an ID of its own
	// Belongs is the ID of the entry the page on the screen belongs to when it has none itself.
	Belongs rx.Getter[string]
	// Column is a menu beside the page. It can be narrowed to its signs. Without it the menu fills the
	// drawer it is in.
	Column bool
	// More are the commands for a group, or for an entry of it when that has an ID too. A mouse finds
	// them behind the dots of the line it points at. Without a mouse the same is in what Arrange opens.
	More func(group, entry string) []widgets.MenuEntry
	// Arrange opens where the menu is arranged. Without it the menu has no such button.
	Arrange func()
	// OnMove moves a focused entry by delta (-1 up, +1 down). It returns true when it moved the entry.
	OnMove func(group, entry string, delta int) bool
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
	// bare is true while the menu also shows what somebody hid.
	bare *rx.Signal[bool]
	// pointed is the line a mouse is on, and stays while the commands of that line are open.
	pointed    *rx.Signal[string]
	pointedSel *rx.Selector[string]
	holds      bool
	frame      *h.ElRef
	topRef     *h.ElRef
	topH       *rx.Signal[float64]
	footH      *rx.Signal[float64]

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
		css.BindProp("--menu-top-room", func(t *rx.Track) string { return menuTopRoom(m.topH.Get(t)) }),
		css.BindProp("--menu-foot-room", func(t *rx.Track) string { return menuFootRoom(m.footH.Get(t), o.Arrange != nil) }),
		h.BindAttr("data-slim", func(t *rx.Track) string { return strconv.FormatBool(m.slim(t)) }),
		h.BindAttr("data-instant", func(t *rx.Track) string { return strconv.FormatBool(still(t) || m.sought(t) != "") }),
		SlidingMark(ctx, m.here),
		SingleKeyShortcut(ctx, KeyPages, func(e h.Event) { e.PreventDefault(); m.search(ctx) }, h.SkipEditable()),
		m.keepInSight(ctx),
		m.top(ctx),
		list,
		h.On("pointerleave", func(h.Event) { m.point("") }),
		h.P(menuNoneStyle.Sheet(), h.Aria("live", "polite"), h.Text(func(t *rx.Track) string {
			Tongue(ctx)(t)
			if m.sought(t) == "" || m.firstVal.Get(t) != "" {
				return ""
			}
			return i18n.T(ctx, "web.menu.none", i18n.Str("text", strings.TrimSpace(m.typed.Get(t))))
		})),
		m.foot(ctx),
	)
}

func newPageMenu(ctx context.Context, o PageMenuOpts) *pageMenu {
	m := &pageMenu{
		o: o, here: Whereto(ctx), rc: router.From(ctx), kept: storage.LocalSignal(ctx, "cashflux.menu", menuKept{}),
		typed: rx.New(""), opened: rx.New(false), bare: rx.New(false), pointed: rx.New(""), frame: &h.ElRef{}, topRef: &h.ElRef{},
		topH: rx.New(0.0), footH: rx.New(0.0),
	}
	if o.Column {
		m.slimVal = rx.NewMemo(ctx, func(t *rx.Track) bool { return m.kept.Get(t).Slim && !m.opened.Get(t) })
	}
	m.soughtVal = rx.NewMemo(ctx, func(t *rx.Track) string { return strings.ToLower(strings.TrimSpace(m.typed.Get(t))) })
	m.firstVal = rx.NewMemo(ctx, func(t *rx.Track) string { return m.findFirst(ctx, t) })
	m.firstSel = rx.NewSelector(ctx, m.firstVal.Get)
	m.hereSel = rx.NewSelector(ctx, m.here)
	m.pointedSel = rx.NewSelector(ctx, m.pointed.Get)
	if o.Belongs != nil {
		m.belongsSel = rx.NewSelector(ctx, o.Belongs)
	}
	if m.rc != nil {
		m.pathSel = rx.NewSelector(ctx, m.rc.Path)
	}
	return m
}

// keepInSight scrolls the column to the current page when that is out of sight: at the start, on another page
// and after the menu became narrow or wide.
func (m *pageMenu) keepInSight(ctx context.Context) h.Item {
	if !m.o.Column {
		return h.Group()
	}
	onceShown(ctx, func(t *rx.Track) { _, _ = m.here(t), m.slim(t) }, func() {
		here := m.frame.Find(`[data-here="true"]`)
		if !here.IsConnected() || !m.topRef.IsConnected() {
			return
		}
		if by := outOfSight(m.frame.BoundingRect(), here.BoundingRect(), m.topRef.BoundingRect().Height, m.frame.Find("[data-menu-foot]").BoundingRect().Height); by != 0 {
			m.frame.SetScrollTop(m.frame.ScrollTop() + by)
		}
	})
	return h.Group()
}

// outOfSight is how far a column scrolls to bring an entry to its middle, or nothing when the entry is in
// sight. The search above and the commands below stay in place and cover the entries under them.
func outOfSight(column, entry h.Rect, top, foot float64) float64 {
	from := entry.Top - column.Top
	if from >= top && from+entry.Height <= column.Height-foot {
		return 0
	}
	return from - column.Height/2
}

// onceShown runs do after a change of what read reads, when the page shows that change. A large change is shown
// in several steps, so a timer alone may run between them and find the page as it was. The timer after the
// last step lets the browser paint first, so that measuring does not hold up the new page.
func onceShown(ctx context.Context, read func(*rx.Track), do func()) {
	var cancel func()
	rx.WatchSync(ctx, func(t *rx.Track) {
		read(t)
		rx.AfterCommit(ctx, func() {
			if cancel != nil {
				cancel()
			}
			cancel = rx.After(ctx, 0, do)
		})
	})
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

func (m *pageMenu) matches(ctx context.Context, t *rx.Track, item MenuItem) bool {
	return strings.Contains(strings.ToLower(item.Label.Getter(ctx)(t)), m.sought(t))
}

// findFirst is the ID of the first entry that was found, which Enter opens.
func (m *pageMenu) findFirst(ctx context.Context, t *rx.Track) string {
	if m.sought(t) == "" {
		return ""
	}
	for _, group := range m.shown(t) {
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
	for _, group := range m.shown(rx.Untracked()) {
		for _, item := range group.Items {
			if want != "" && item.ID == want {
				if item.elsewhere() { // the next Enter opens it: only a link may open a tab
					m.frame.Find(`[data-first="true"] a`).Focus()
					return
				}
				m.rc.Navigate(item.Href)
				m.picked(item)
				return
			}
		}
	}
}

// picked puts the menu back as it was before the search.
func (m *pageMenu) picked(item MenuItem) {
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
	items := []h.Item{menuTopStyle.Sheet(), h.Data("menu-top", ""), h.Ref(m.topRef), heightOf(m.topH)}
	if m.o.Column {
		wide, narrow := kit.Msg("web.menu.wide").Getter(ctx), kit.Msg("web.menu.narrow").Getter(ctx)
		items = append(items,
			h.IfElse(m.slim, func(ctx context.Context) h.Node {
				return m.sign(ctx, "menu-search", lens, kit.Msg("web.menu.search"), func() { m.search(ctx) })
			}, m.field),
			m.sign(ctx, "menu-narrow", func(context.Context) h.Node { return picColumn.draw(glyph.AnimSpecial, glyph.OnHover) }, kit.Fn(func(t *rx.Track) string {
				if m.slim(t) {
					return wide(t)
				}
				return narrow(t)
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
	sameGroup := func(a, b MenuGroup) bool { return navGroupEqual(ctx, a, b) }
	return h.ForSlice(m.shown, func(g MenuGroup) string { return g.ID }, sameGroup, func(ctx context.Context, g rx.Read[MenuGroup], idx rx.Read[int]) h.Node {
		return m.group(ctx, g, slim)
	})
}

func (m *pageMenu) group(ctx context.Context, group rx.Read[MenuGroup], slim bool) h.Node {
	id := group.Peek().ID
	name := newestText(group.Peek().Label, func(t *rx.Track) kit.Text { return group.Get(t).Label })
	lines := kit.Common{}.ElementID(ctx, "menu-"+id)
	closed := rx.NewMemo(ctx, func(t *rx.Track) bool { return m.folded(t, id) })
	fold := func(want bool) { m.fold(id, want) }
	seen := func(t *rx.Track) bool {
		if m.sought(t) == "" {
			return len(group.Get(t).Items) > 0
		}
		return slices.ContainsFunc(group.Get(t).Items, func(item MenuItem) bool { return m.matches(ctx, t, item) })
	}
	sameItem := func(a, b MenuItem) bool { return navItemEqual(ctx, a, b) }
	return h.Div(menuGroupStyle.Sheet(), h.Data("area", id), h.BindAttr("data-hidden", func(t *rx.Track) string { return strconv.FormatBool(group.Get(t).Hidden) }), h.BindAttr("data-shown", func(t *rx.Track) string { return strconv.FormatBool(seen(t)) }),
		h.BindAttr("data-folded", func(t *rx.Track) string {
			return strconv.FormatBool(closed.Get(t) && m.sought(t) == "")
		}),
		h.Div(menuHeadRowStyle.Sheet(), m.points(id, ""), h.Button(menuHeadStyle.Sheet(), h.Type("button"), h.ID(lines+"-fold"), h.Aria("controls", lines), name.Attr(ctx, "aria-label"), name.Attr(ctx, "title"),
			h.BindAttr("aria-expanded", func(t *rx.Track) string { return strconv.FormatBool(!closed.Get(t) || m.sought(t) != "") }),
			h.OnClick(func(h.Event) { fold(!closed.Peek()) }), arrowKeys(func() bool { return closed.Peek() }, fold),
			groupSign(ctx, group.Peek()), h.Span(menuWordsStyle.Sheet(), name.Node(ctx)), h.Span(menuArrowStyle.Sheet(), IconChevron.Draw(ctx))), m.dots(ctx, id, "", name, slim)),
		h.Ul(menuListStyle.Sheet(), h.ID(lines), h.Role("list"), name.Attr(ctx, "aria-label"), h.BindAttr("data-layout", func(t *rx.Track) string {
			if slim {
				return ""
			}
			return string(group.Get(t).Layout)
		}),
			h.ForSlice(func(t *rx.Track) []MenuItem { return group.Get(t).Items }, func(item MenuItem) string {
				return item.ID + "\x00" + item.Href + "\x00" + strconv.FormatBool(group.Peek().Layout == MenuSigns)
			}, sameItem,
				func(ctx context.Context, item rx.Read[MenuItem], _ rx.Read[int]) h.Node {
					first := item.Peek()
					return h.Li(menuLineStyle.Sheet(), m.points(id, first.ID), h.BindAttr("data-hidden", func(t *rx.Track) string { return strconv.FormatBool(item.Get(t).Hidden) }),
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
						h.Div(menuFoldStyle.Sheet(), m.entry(ctx, id, item, slim, group.Peek().Layout == MenuSigns), m.dots(ctx, id, first.ID, itemName(item), slim || group.Peek().Layout == MenuSigns)))
				})))
}

// newestText is a name that the menu keeps on the screen. What a household wrote can be written anew while
// the line stays, so it is asked for again. The app's own names only change with the language, and follow it.
func newestText(first kit.Text, now rx.Getter[kit.Text]) kit.Text {
	if _, written := first.Literal(); !written {
		return first
	}
	return kit.Fn(func(t *rx.Track) string {
		text, _ := now(t).Literal()
		return text
	})
}

func itemName(item rx.Read[MenuItem]) kit.Text {
	return newestText(item.Peek().Label, func(t *rx.Track) kit.Text { return item.Get(t).Label })
}

// entry is the link to a page. In a narrow menu, and where a group has only signs, it is a sign that says
// its name when one points at it.
func (m *pageMenu) entry(ctx context.Context, groupID string, item rx.Read[MenuItem], slim, sign bool) h.Node {
	first, name := item.Peek(), itemName(item)
	link := func(ctx context.Context, attrs []h.Item) h.Node {
		words := []h.Item{menuNameStyle.Sheet(), name.Node(ctx)}
		if slim || sign {
			words = append(words, ds.SrOnly)
		}
		aItems := make([]h.Item, 0, len(attrs)+8)
		aItems = append(aItems, h.Href(first.Href))
		if first.elsewhere() {
			aItems = append(aItems, h.Attr("target", "_blank"), h.Attr("rel", "noopener noreferrer"))
			words = append(words, h.Span(ds.SrOnly, h.T(" "), kit.Msg("web.menu.tab").Node(ctx)))
		} else if m.pathSel != nil {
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
				if m.rc != nil && !first.elsewhere() && !ev.DefaultPrevented() && !ev.CtrlKey() && !ev.MetaKey() && !ev.ShiftKey() && !ev.AltKey() && ev.Button() == 0 {
					ev.PreventDefault()
					m.rc.Navigate(first.Href)
				}
				m.picked(item.Peek())
			}),
			h.OnKeyDown(func(ev h.Event) {
				if m.o.OnMove == nil || !ev.AltKey() || ev.CtrlKey() || ev.MetaKey() || ev.ShiftKey() || ev.IsComposing() {
					return
				}
				delta := 0
				switch ev.Key() {
				case "ArrowUp":
					delta = -1
				case "ArrowDown":
					delta = 1
				default:
					return
				}
				if m.o.OnMove(groupID, first.ID, delta) {
					ev.PreventDefault()
					rx.AfterCommit(ctx, func() {
						m.frame.Find(`[data-nav-item="` + first.ID + `"]`).Focus()
					})
				}
			}),
		)
		return h.A(aItems...)
	}
	if !slim && !sign {
		return link(ctx, nil)
	}
	where := a11y.Right
	if !slim {
		where = a11y.Bottom
	}
	return widgets.Tooltip(ctx, widgets.TooltipOpts{Common: kit.Common{ID: "menu-" + first.ID}, Text: name, Placement: where, For: link})
}

func menuTopRoom(height float64) string {
	inner := "var(--menu-tall)"
	if height > 0 {
		inner = strconv.FormatFloat(height, 'f', 1, 64) + "px"
	}
	return "calc(" + inner + " + var(--menu-above, 0px) + var(--fw-space-sm) + var(--fw-border-width) + var(--fw-space-2xs))"
}

func menuFootRoom(height float64, shown bool) string {
	if !shown {
		return "0px"
	}
	inner := "var(--menu-tall)"
	if height > 0 {
		inner = strconv.FormatFloat(height, 'f', 1, 64) + "px"
	}
	return "calc(" + inner + " + 2 * var(--fw-space-xs) + var(--fw-border-width) + var(--fw-space-2xs))"
}

func navGroupEqual(ctx context.Context, a, b MenuGroup) bool {
	if a.ID != b.ID || a.Hidden != b.Hidden || a.Layout != b.Layout || len(a.Items) != len(b.Items) || !navTextEqual(ctx, a.Label, b.Label) {
		return false
	}
	for i := range a.Items {
		if !navItemEqual(ctx, a.Items[i], b.Items[i]) {
			return false
		}
	}
	return true
}

func navItemEqual(ctx context.Context, a, b MenuItem) bool {
	return a.ID == b.ID && a.Href == b.Href && a.Hidden == b.Hidden && navTextEqual(ctx, a.Label, b.Label)
}

func navTextEqual(ctx context.Context, a, b kit.Text) bool {
	al, aok := a.Literal()
	bl, bok := b.Literal()
	if aok || bok {
		return aok && bok && al == bl
	}
	return a.Resolve(ctx) == b.Resolve(ctx)
}
