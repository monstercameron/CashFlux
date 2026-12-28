// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"fmt"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// ThemeInks are the colours of one mode of a theme, as they are saved.
type ThemeInks struct{ Page, Panel, Text, Quiet, MoneyIn, Accent string }

var (
	themePictureStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: block; inline-size: 100%; aspect-ratio: 3 / 2; border: var(--fw-line-default); border-radius: var(--fw-radius-sm)"))
	}}
	inkDotStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: block; inline-size: var(--fw-icon-inline); block-size: var(--fw-icon-inline)"))
	}}
)

// GalleryLook is how the choices of a Gallery stand.
type GalleryLook string

// The looks: names below pictures in even columns, or names beside dots one after the other.
const (
	GalleryPictures GalleryLook = "pictures"
	GalleryDots     GalleryLook = "dots"
)

// Gallery is one of a few that are chosen by how they look. Each is a button of its own with its picture, and
// the chosen one has a frame in the colour of what can be pressed, so that no picture stands on dark.
func Gallery(ctx context.Context, look GalleryLook, o kit.SegmentedOpts) h.Node {
	o.Wrap, o.Attrs = true, append([]h.Item{h.Data("gallery", string(look))}, o.Attrs...)
	return kit.Segmented(ctx, o)
}

func galleryRules() []css.GlobalRule {
	const (
		all      = `[role="group"][data-gallery]`
		pictures = `[role="group"][data-gallery="pictures"]`
		dots     = `[role="group"][data-gallery="dots"]`
	)
	return []css.GlobalRule{
		css.Global(css.LayerWhen, all, css.Decls("inline-size: 100%; gap: var(--fw-space-xs)")),
		css.Global(css.LayerWhen, pictures, css.Decls("display: grid; grid-template-columns: repeat(3, minmax(0, 1fr))"),
			css.Container("(min-width: 36rem)", css.Decls("grid-template-columns: repeat(6, minmax(0, 1fr))"))),
		css.Global(css.LayerWhen, all+` > button[aria-pressed="true"]`, css.Decls("background: var(--fw-surface-elev); color: var(--fw-fg); border-color: var(--fw-blue); box-shadow: inset 0 0 0 var(--fw-border-width) var(--fw-blue)")),
		css.Global(css.LayerWhen, pictures+" > button", css.Decls("display: flex; align-items: start; justify-content: center; padding: var(--fw-space-xs)")),
		css.Global(css.LayerWhen, dots, css.Decls("gap: var(--fw-space-2xs)")),
		css.Global(css.LayerWhen, dots+" > button", css.Decls("padding: var(--fw-space-2xs) var(--fw-space-sm)")),
		css.Global(css.LayerWhen, pictures+" > button > span", css.Decls("display: grid; justify-items: center")),
		css.Global(css.LayerWhen, pictures+" > button > span > [aria-hidden]", css.Decls("inline-size: 100%")),
	}
}

// ThemePicture is a small page in the colours of a theme, light on the left and dark on the right. Its colours
// are what somebody chooses here, so they are not tokens. The name of the theme stands beside it.
func ThemePicture(light, dark ThemeInks) func(context.Context) h.Node {
	return func(context.Context) h.Node {
		items := []h.Item{themePictureStyle.Sheet(), h.Attr("viewBox", "0 0 48 32"), h.Aria("hidden", "true"), h.Attr("focusable", "false")}
		for i, ink := range []ThemeInks{light, dark} {
			left := 24 * i
			for _, box := range []struct {
				ink                 string
				x, y, width, height int
			}{
				{ink.Page, 0, 0, 24, 32}, {ink.Text, 3, 4, 11, 2}, {ink.Panel, 3, 9, 18, 20},
				{ink.Quiet, 6, 12, 7, 1}, {ink.MoneyIn, 6, 16, 12, 3}, {ink.Accent, 6, 22, 8, 4},
			} {
				items = append(items, h.Path(h.Attr("fill", box.ink), h.Attr("d", fmt.Sprintf("M%d %dh%dv%dh-%dz", left+box.x, box.y, box.width, box.height, box.width))))
			}
		}
		return h.Svg(items...)
	}
}

// InkDot is a dot in a colour somebody can choose: its left half as it is in light, its right half in dark.
func InkDot(light, dark string) func(context.Context) h.Node {
	return func(context.Context) h.Node {
		return h.Svg(inkDotStyle.Sheet(), h.Attr("viewBox", "0 0 24 24"), h.Aria("hidden", "true"), h.Attr("focusable", "false"),
			h.Path(h.Attr("fill", light), h.Attr("d", "M12 2a10 10 0 0 0 0 20z")), h.Path(h.Attr("fill", dark), h.Attr("d", "M12 2a10 10 0 0 1 0 20z")),
			h.Circle(h.Attr("cx", "12"), h.Attr("cy", "12"), h.Attr("r", "10"), h.Attr("fill", "none"), h.Attr("stroke", "currentColor"), h.Attr("stroke-width", "2")))
	}
}
