// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/a11y"
	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// PageShown is the part of a long list that is on screen.
type PageShown struct {
	// Skipped is how many records come before it, Size how many a page has, and Count how many there are.
	Skipped, Size, Count int
}

func (p PageShown) page() int  { return p.Skipped/max(p.Size, 1) + 1 }
func (p PageShown) pages() int { return (max(p.Count, 1)-1)/max(p.Size, 1) + 1 }

// PagerOpts parameterises Pager.
type PagerOpts struct {
	Shown rx.Getter[PageShown]
	// Sizes are how many records a page can have, the smallest first.
	Sizes          []int
	OnPage, OnSize func(int)
	// List is the element of the list. A new page starts at its top.
	List *h.ElRef
}

// Pager says which part of a long list is on screen, turns its pages and lets people choose how many
// records a page has. It is there while the list is longer than its smallest page.
func Pager(ctx context.Context, o PagerOpts) h.Node {
	return h.If(func(t *rx.Track) bool { return o.Shown(t).Count > o.Sizes[0] }, func(ctx context.Context) h.Node {
		return atRest(ctx, pagerRoom.Sheet(), func(ctx context.Context) h.Node { return pageControls(ctx, o) })
	})
}

func pageControls(ctx context.Context, o PagerOpts) h.Node {
	page := rx.New(1)
	rx.WatchSync(ctx, func(t *rx.Track) { page.Set(o.Shown(t).page()) })
	turned := func(do func(int)) func(int) {
		return func(n int) {
			do(n)
			if o.List != nil && o.List.BoundingRect().Top < 0 {
				o.List.ScrollIntoView(h.ScrollOpts{Block: "start"})
			}
		}
	}
	return h.Div(pagerStyle.Sheet(), onScreen(),
		h.Span(ds.Muted, h.Aria("live", "polite"), h.Text(func(t *rx.Track) string { Tongue(ctx)(t); return pagerSays(ctx, o.Shown(t)) })),
		h.If(func(t *rx.Track) bool { return o.Shown(t).pages() > 1 }, func(ctx context.Context) h.Node {
			return h.Key(observers.MatchMedia(ctx, ds.BelowMD), func(ctx context.Context, narrow bool) h.Node {
				return widgets.Pagination(ctx, widgets.PaginationOpts{
					Page: page, PagesFn: func(t *rx.Track) int { return o.Shown(t).pages() }, Compact: narrow, OnChange: turned(o.OnPage),
				})
			})
		}),
		pageSize(ctx, o, turned(o.OnSize)))
}

func pagerSays(ctx context.Context, now PageShown) string {
	return i18n.T(ctx, "web.pager.shown", Count("first", now.Skipped+1), Count("last", min(now.Skipped+now.Size, now.Count)), Count("count", now.Count))
}

func pageSize(ctx context.Context, o PagerOpts, choose func(int)) h.Node {
	name := func(size int) kit.Text { return kit.Msg("web.pager.size", Count("count", size)) }
	var entries []widgets.MenuEntry
	for _, size := range o.Sizes {
		entries = append(entries, widgets.MenuEntry{
			ID: strconv.Itoa(size), Label: name(size), Radio: true, OnSelect: func() { choose(size) },
			Checked: func(t *rx.Track) bool { return o.Shown(t).Size == size },
		})
	}
	return Menu(ctx, widgets.MenuOpts{
		Common: kit.Common{ID: "page-size", Size: kit.SizeSm}, Variant: kit.Outline, Items: entries, Placement: a11y.BottomEnd,
		Label: kit.Fn(func(t *rx.Track) string { return name(o.Shown(t).Size).Getter(ctx)(t) }),
	})
}

// pagerRoom is as high as the pager: one line, or two on a phone.
var pagerRoom = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("--line: var(--fw-control-icon); height: var(--line)"),
		css.Media(ds.Coarse, css.Decls("--line: max(var(--fw-control-icon), var(--fw-touch-target))")),
		css.Media(ds.BelowMD, css.Decls("height: calc(2 * var(--line) + var(--fw-space-xs))")))
}}

var pagerStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: var(--fw-space-xs) var(--fw-space-md); font-size: var(--fw-text-md); font-variant-numeric: tabular-nums"))
}}
