// SPDX-License-Identifier: MIT

package stopgap

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// SectionLink is one entry in a SectionNav.
type SectionLink struct {
	ID    string // the section's element ID
	Label kit.Text
}

// SectionNav is an index of a long page that follows the reader. Make one per
// page, put Mark on each section and Node where the index goes.
//
// Stands in for monstercameron/GoWebFrameWidgets#183.
type SectionNav struct {
	links   []SectionLink
	refs    map[string]*h.ElRef
	inView  map[string]*rx.Signal[bool]
	current *rx.Memo[string]
	calm    rx.Getter[bool]
}

// readingBand is the part of the viewport where a section counts as being read:
// from a little under the top edge to the middle.
const readingBand = "-10% 0px -50% 0px"

var (
	sectionNav = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: sticky; top: var(--fw-space-md); font-size: var(--fw-text-md)"),
			css.Media(ds.BelowMD, css.Decls("top: 0; z-index: var(--fw-z-raised); overflow-x: auto; background: var(--fw-bg); border-bottom: var(--fw-line-subtle)")))
	}}
	sectionList = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; flex-direction: column; margin: 0; padding: 0; list-style: none"),
			css.Media(ds.BelowMD, css.Decls("flex-direction: row")))
	}}
	sectionLink = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; align-items: center; padding: var(--fw-space-2xs) var(--fw-space-sm); color: var(--fw-muted); text-decoration: none; border-inline-start: var(--fw-border-width-strong) solid transparent"),
			css.Hover(css.Decls("color: var(--fw-fg)")),
			css.AttrSel(`[aria-current="true"]`, css.Decls("color: var(--fw-blue); border-inline-start-color: var(--fw-blue); font-weight: var(--fw-weight-semibold)")),
			css.Media(ds.BelowMD, css.Decls("white-space: nowrap")),
			ds.Touch(), ds.FocusRing)
	}}
)

// NewSectionNav returns an index of the given sections, in page order.
func NewSectionNav(ctx context.Context, links []SectionLink) *SectionNav {
	n := &SectionNav{links: links, refs: map[string]*h.ElRef{}, inView: map[string]*rx.Signal[bool]{}, calm: observers.ReducedMotion(ctx)}
	for _, l := range links {
		n.refs[l.ID] = &h.ElRef{}
		n.inView[l.ID] = rx.New(false)
	}
	last := ""
	n.current = rx.NewMemo(ctx, func(t *rx.Track) string {
		found := ""
		for _, l := range n.links {
			// Read every signal, so a change to a later section is not missed.
			if n.inView[l.ID].Get(t) && found == "" {
				found = l.ID
			}
		}
		if found != "" {
			last = found
		}
		// Between two sections the one just read stays marked.
		return last
	})
	return n
}

// Current is the ID of the section being read, or empty before the first one.
func (n *SectionNav) Current(t *rx.Track) string { return n.current.Get(t) }

// Mark goes on the element of the section with this ID. It sets the element's ID,
// lets it take focus from the index, and watches it.
func (n *SectionNav) Mark(id string) h.Item {
	ref, ok := n.refs[id]
	if !ok {
		return h.ID(id)
	}
	return h.Group(h.ID(id), h.TabIndex(-1), h.Ref(ref), h.OnMount(func(ctx context.Context, _ *h.ElRef) {
		entry := observers.ObserveIntersection(ctx, observable(ref), observers.IntersectionOpts{RootMargin: readingBand})
		rx.WatchSync(ctx, func(t *rx.Track) { n.inView[id].Set(entry(t).IsIntersecting) })
	}))
}

// Node renders the index. label names the landmark. On phones it is a row that
// scrolls sideways; from tablets up it is a column.
func (n *SectionNav) Node(ctx context.Context, label kit.Text) h.Node {
	items := []h.Item{sectionList.Sheet()}
	for _, l := range n.links {
		items = append(items, h.Li(h.A(sectionLink.Sheet(), h.Href("#"+l.ID), l.Label.Node(ctx),
			h.BindAttr("aria-current", func(t *rx.Track) string {
				if n.current.Get(t) == l.ID {
					return "true"
				}
				return ""
			}),
			h.OnClick(func(e h.Event) {
				if e.CtrlKey() || e.MetaKey() || e.ShiftKey() || e.AltKey() {
					return
				}
				// The router owns the address, so scroll here and leave it alone.
				e.PreventDefault()
				scrollTo(n.refs[l.ID], n.calm)
			}))))
	}
	return h.Nav(sectionNav.Sheet(), label.Attr(ctx, "aria-label"), h.Ol(items...))
}

// scrollTo brings an element to the top of its scroller and moves focus to it, so
// that the next Tab carries on from there.
func scrollTo(ref *h.ElRef, calm rx.Getter[bool]) {
	behavior := "smooth"
	if calm(rx.Untracked()) {
		behavior = "auto"
	}
	// Focus first: focusing can jump the page, and the scroll then settles it.
	ref.Focus()
	ref.ScrollIntoView(h.ScrollOpts{Behavior: behavior, Block: "start"})
}
