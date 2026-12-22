// SPDX-License-Identifier: MIT

package stopgap

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// BottomBarItem is one destination or command in a BottomBar.
type BottomBarItem struct {
	ID    string
	Label kit.Text
	Icon  func(context.Context) h.Node // decorative; the label names the item
	// Href is a path in the app. The item is current on that path and on the
	// paths below it. An item without one is a button.
	Href    string
	Badge   kit.Text        // short count or word beside the label
	Open    rx.Getter[bool] // for a button that opens a sheet: its aria-expanded state
	OnClick func()          // runs for a button, and before a link is followed
}

// BottomBarOpts parameterises BottomBar.
type BottomBarOpts struct {
	kit.Common
	Label kit.Text // names the landmark
	Items []BottomBarItem
}

var (
	bottomBar = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: none"),
			css.Media(ds.BelowMD, css.Decls("display: grid; grid-auto-flow: column; grid-auto-columns: minmax(0, 1fr); position: fixed; inset-inline: 0; bottom: 0; z-index: var(--fw-z-sticky); padding-bottom: env(safe-area-inset-bottom); background: var(--fw-surface-elev); border-top: var(--fw-line-subtle); font-family: var(--fw-font-body)")))
	}}
	bottomBarItem = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; flex-direction: column; align-items: center; justify-content: center; gap: var(--fw-space-2xs); min-width: 0; min-height: var(--fw-touch-target); padding: var(--fw-space-xs) 0; border: 0; background: transparent; color: var(--fw-muted); font: inherit; font-size: var(--fw-text-xs); text-decoration: none; cursor: pointer; transition: var(--fw-transition-color)"),
			css.AttrSel(`[aria-current="page"]`, css.Decls("color: var(--fw-blue); font-weight: var(--fw-weight-semibold); box-shadow: inset 0 var(--fw-border-width-strong) 0 var(--fw-blue)")),
			css.AttrSel(`[aria-expanded="true"]`, css.Decls("color: var(--fw-blue)")),
			ds.FocusRing)
	}}
	bottomBarLabel = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("max-width: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap"))
	}}
	bottomBarBadge = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("margin-inline-start: var(--fw-space-2xs); font-variant-numeric: tabular-nums; font-weight: var(--fw-weight-semibold)"))
	}}
	bottomBarSpace = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Media(ds.BelowMD, css.Decls("padding-bottom: calc(var(--fw-touch-target) + var(--fw-space-lg) + env(safe-area-inset-bottom))")))
	}}
)

// BottomBar is the phone navigation: up to five destinations fixed to the bottom
// edge, clear of the home indicator. It shows only below the md breakpoint, where
// the side rail is hidden. Put BottomBarSpace on the page content so the bar never
// covers the last row.
//
// widgets.BottomBar takes text glyphs, and these icons are drawn. Stands in for
// monstercameron/GoWebFrameWidgets#210.
func BottomBar(ctx context.Context, o BottomBarOpts) h.Node {
	id := o.ElementID(ctx, "bottombar")
	nav := []h.Item{bottomBar.Sheet(), h.ID(id), o.Label.Attr(ctx, "aria-label")}
	nav = append(nav, o.Attrs...)
	for _, it := range o.Items {
		body := []h.Item{bottomBarItem.Sheet()}
		if it.ID != "" {
			body = append(body, h.ID(id+"-"+it.ID))
		}
		if it.Icon != nil {
			body = append(body, h.Span(h.Aria("hidden", "true"), it.Icon(ctx)))
		}
		label := []h.Item{bottomBarLabel.Sheet(), it.Label.Node(ctx)}
		if !it.Badge.Zero() {
			label = append(label, h.Span(bottomBarBadge.Sheet(), it.Badge.Node(ctx)))
		}
		body = append(body, h.Span(label...))
		if it.OnClick != nil {
			body = append(body, h.Click(it.OnClick))
		}
		if it.Href != "" {
			// The home path is a prefix of every path, so it matches exactly.
			nav = append(nav, router.LinkWith(it.Href, router.LinkOptions{MatchPrefix: it.Href != "/"}, body...))
			continue
		}
		if it.Open != nil {
			body = append(body, h.BindAttr("aria-expanded", func(t *rx.Track) string {
				if it.Open(t) {
					return "true"
				}
				return "false"
			}))
		}
		nav = append(nav, h.Button(append([]h.Item{h.Type("button")}, body...)...))
	}
	return h.Nav(nav...)
}

// BottomBarSpace keeps the end of the page clear of a BottomBar on phones.
func BottomBarSpace() h.Item { return bottomBarSpace.Sheet() }
