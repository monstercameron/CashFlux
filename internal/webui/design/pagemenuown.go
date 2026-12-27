// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/a11y"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
	"github.com/monstercameron/GoWebFrameWidgets/widgets/glyph"
)

// MenuLayout is how the entries of a group stand in the menu beside the page. A narrow menu has one column
// of signs whatever the layout.
type MenuLayout string

// The layouts.
const (
	MenuList  MenuLayout = ""      // one below the other
	MenuTiles MenuLayout = "tiles" // two beside each other, the sign above the name
	MenuSigns MenuLayout = "signs" // only the signs, in rows
)

// MenuGroup is a part of the PageMenu.
type MenuGroup struct {
	ID    string
	Label kit.Text
	// Sign stands before the name. Without it that is the sign of the area with the ID of the group.
	Sign   func(context.Context) h.Node
	Layout MenuLayout
	// Hidden groups show only when somebody asks for what is hidden, or finds them with the search.
	Hidden bool
	Items  []MenuItem
}

// MenuItem is an entry of the PageMenu. An address that begins with https:// opens in a new tab.
type MenuItem struct {
	widgets.NavItem
	Hidden bool
}

func (i MenuItem) elsewhere() bool { return strings.HasPrefix(i.Href, "https://") }

// The pictures for what somebody arranged: a heart that beats, and a folder for a group.
var picHeart = &picture{"heart", []signPart{{path: "M12 20 4.6 12.6a4.7 4.7 0 0 1 6.6-6.6l.8.8.8-.8a4.7 4.7 0 0 1 6.6 6.6z", x: 12, y: 12.5, move: away("scale(1.16)", signBrisk, signNow)}}}

var (
	heartSign  = sign{area: AreaOwn, picture: picHeart}
	groupsSign = sign{area: AreaOwn, glyph: glyph.Folder}
	linkSign   = sign{area: AreaOwn, glyph: glyph.Link}
)

// FavouriteSign, GroupSign and LinkSign stand in the menu for what a person put there: favourites, a group
// and an address.
func FavouriteSign(ctx context.Context) h.Node { return menuSignOf(ctx, heartSign) }

// GroupSign stands for a group somebody made.
func GroupSign(ctx context.Context) h.Node { return menuSignOf(ctx, groupsSign) }

// LinkSign stands for an address somebody typed.
func LinkSign(ctx context.Context) h.Node { return menuSignOf(ctx, linkSign) }

func menuSignOf(ctx context.Context, s sign) h.Node {
	return h.Span(signStyle.Sheet(), h.Data("area", string(s.area)), h.Aria("hidden", "true"), s.draw(ctx, glyph.AnimSpecial, glyph.OnHover))
}

func groupSign(ctx context.Context, group MenuGroup) h.Node {
	if group.Sign != nil {
		return group.Sign(ctx)
	}
	return areaSign(ctx, Area(group.ID))
}

// shown are the groups and entries that can be seen. A search finds what is hidden, too.
func (m *pageMenu) shown(t *rx.Track) []MenuGroup {
	all := m.o.Groups(t)
	if m.bare.Get(t) || m.sought(t) != "" {
		return all
	}
	out := make([]MenuGroup, 0, len(all))
	for _, group := range all {
		if group.Hidden {
			continue
		}
		if slices.ContainsFunc(group.Items, func(item MenuItem) bool { return item.Hidden }) {
			group.Items = slices.DeleteFunc(slices.Clone(group.Items), func(item MenuItem) bool { return item.Hidden })
		}
		if len(group.Items) > 0 {
			out = append(out, group)
		}
	}
	return out
}

// hidden is how many entries somebody hid.
func (m *pageMenu) hidden(t *rx.Track) int {
	count := 0
	for _, group := range m.o.Groups(t) {
		for _, item := range group.Items {
			if group.Hidden || item.Hidden {
				count++
			}
		}
	}
	return count
}

func lineKey(group, entry string) string { return group + "\x00" + entry }

func (m *pageMenu) point(line string) {
	if !m.holds {
		m.pointed.Set(line)
	}
}

func (m *pageMenu) points(group, entry string) h.Item {
	if m.o.More == nil {
		return h.Group()
	}
	return h.OnPointerEnter(func(e h.Event) {
		if e.PointerType() != "touch" {
			m.point(lineKey(group, entry))
		}
	})
}

// dots open the commands of the line a mouse is on. Only that line has them, so the menu is no larger for it.
// They are no stop for the Tab key, which would have twice as many: the keyboard has the drawer.
func (m *pageMenu) dots(ctx context.Context, group, entry string, name kit.Text, none bool) h.Node {
	if m.o.More == nil || none {
		return h.Fragment()
	}
	return h.If(func(t *rx.Track) bool { return m.pointedSel.IsSelected(t, lineKey(group, entry)) }, func(ctx context.Context) h.Node {
		entries := m.o.More(group, entry)
		if len(entries) == 0 {
			return h.Fragment()
		}
		rx.OnCleanup(ctx, func() { m.holds = false })
		return h.Div(menuDotsStyle.Sheet(), Menu(ctx, widgets.MenuOpts{
			Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Fn(func(t *rx.Track) string {
				i18n.Locale(ctx)(t)
				return i18n.T(ctx, "web.menu.more", i18n.Str("name", name.Getter(ctx)(t)))
			}), Attrs: []h.Item{h.TabIndex(-1)}},
			IconOnly: true, Variant: kit.Ghost, Leading: IconDots.Draw, Items: entries, Placement: a11y.BottomStart,
			OnOpenChange: func(open bool) { m.holds = open },
		}))
	})
}

// foot leads to where the menu is arranged, and shows for a while what is hidden.
func (m *pageMenu) foot(ctx context.Context) h.Node {
	if m.o.Arrange == nil {
		return h.Fragment()
	}
	some := rx.NewMemo(ctx, func(t *rx.Track) bool { return m.hidden(t) > 0 })
	says := kit.Fn(func(t *rx.Track) string {
		i18n.Locale(ctx)(t)
		return i18n.Plural(ctx, "web.menu.hidden", float64(m.hidden(t)))
	})
	count := kit.Fn(func(t *rx.Track) string { return strconv.Itoa(m.hidden(t)) })
	eye := func(ctx context.Context) h.Node {
		return glyph.Glyph(ctx, glyph.Opts{Symbol: glyph.Eye, Decorative: true, Inline: true, Active: func(t *rx.Track) bool { return !m.bare.Get(t) }})
	}
	narrow := m.slim
	if m.slimVal == nil {
		narrow = rx.Const(false)
	}
	return h.Div(menuFootStyle.Sheet(), h.Data("menu-foot", ""), heightOf(m.footH), h.Key(narrow, func(ctx context.Context, slim bool) h.Node {
		press := func(id string, name, label kit.Text, icon func(context.Context) h.Node, do func(), attrs ...h.Item) h.Node {
			attrs = append(attrs, name.Attr(ctx, "title"))
			if slim {
				attrs = append(attrs, h.Data("menu-button", "")) // as wide as the column
			}
			return Button(ctx, kit.ButtonOpts{
				Common: kit.Common{ID: id, Size: kit.SizeSm, AriaLabel: name, Attrs: attrs},
				Label:  label, IconOnly: slim, Variant: kit.Ghost, Leading: icon, OnClick: do,
			})
		}
		return h.Fragment(
			press("menu-arrange", kit.Msg("web.menu.arrange"), kit.Msg("web.menu.arrange"), func(ctx context.Context) h.Node {
				return sign{picture: picSettings}.draw(ctx, glyph.AnimSpecial, glyph.OnHover)
			}, m.o.Arrange),
			h.If(some.Get, func(context.Context) h.Node {
				return press("menu-hidden", says, count, eye, func() { m.bare.Set(!m.bare.Peek()) },
					h.BindAttr("aria-pressed", func(t *rx.Track) string { return strconv.FormatBool(m.bare.Get(t)) }))
			}),
		)
	}))
}
