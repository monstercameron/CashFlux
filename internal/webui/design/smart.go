// SPDX-License-Identifier: MIT

package design

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// smartStyle puts a plus on the upper right corner of a button's border, in the colour of its words. The
// words after the slash are for screen readers, which hear the title instead.
var smartStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("position: relative; overflow: visible; border-color: currentColor"),
		css.After(css.Decls(`content: "+" / ""; position: absolute; inset-block-start: calc(-0.5 * var(--fw-space-md)); inset-inline-end: calc(-0.5 * var(--fw-space-sm)); `+
			`display: grid; place-items: center; inline-size: var(--fw-space-md); block-size: var(--fw-space-md); border: var(--fw-border-width) solid currentColor; border-radius: 50%; `+
			`background: var(--fw-surface); color: inherit; font-size: var(--fw-text-sm); font-weight: var(--fw-weight-bold); line-height: 1; pointer-events: none`)))
}}

// Smart marks a button as a suggestion of Smart+, which means that a service made it and not this device.
func Smart(ctx context.Context, a widgets.Action) widgets.Action {
	a.ID += "-smart" // so that a row is drawn again when its suggestion comes from somewhere else
	return smartMark(ctx, a, "web.smart")
}

// SmartWith marks a button that uses Smart+ when pressed, using titleKey for its tooltip instead of saying
// that Smart+ suggested it.
func SmartWith(ctx context.Context, a widgets.Action, titleKey string) widgets.Action {
	return smartMark(ctx, a, titleKey)
}

func smartMark(ctx context.Context, a widgets.Action, titleKey string) widgets.Action {
	a.Attrs = append(a.Attrs[:len(a.Attrs):len(a.Attrs)], smartStyle.Sheet(), h.BindAttr("title", i18n.BindT(ctx, titleKey)), h.Data("smart", "true"))
	return a
}

// SmartEntry marks a menu entry as using Smart+. menuSigns draws the plus on its glyph.
func SmartEntry(e widgets.MenuEntry) widgets.MenuEntry {
	e.Attrs = append(e.Attrs[:len(e.Attrs):len(e.Attrs)], h.Data("smart", "true"))
	return e
}
