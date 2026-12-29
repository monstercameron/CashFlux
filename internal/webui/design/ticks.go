// SPDX-License-Identifier: MIT

package design

import (
	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
)

// Ticks goes around a widgets.List whose lines are ticked one by one. Each gets a box, so that people see what they can
// do before they have ticked any. The widget shows a tick, and nothing where there is none.
func Ticks() h.Item { return h.Data("ticks", "") }

// tickRules are for lines to tick, and for the steps that they are one of.
func tickRules() []css.GlobalRule {
	const (
		box      = `[data-ticks] [role="option"] > [aria-hidden]:first-child`
		stepLine = `div[data-compact="narrow"]`
		ticked   = `[data-ticks] [role="option"][aria-selected="true"] > [aria-hidden]:first-child`
	)
	return []css.GlobalRule{
		css.Global(css.LayerWhen, box, css.Decls("box-sizing: border-box; align-self: center; display: grid; place-items: center; inline-size: 1.25rem; block-size: 1.25rem; border: var(--fw-border-width) solid var(--fw-border-strong); border-radius: var(--fw-radius-sm); background: var(--fw-surface); font-size: var(--fw-text-sm); line-height: 1")),
		css.Global(css.LayerWhen, ticked, css.Decls("border-color: var(--fw-accent); background: var(--fw-accent); color: var(--fw-accent-fg)")),
		// The line that names the step touched the first field, and looked like a part of it.
		css.Global(css.LayerWhen, stepLine, css.Decls("margin-block-end: var(--fw-space-sm)")),
		css.GlobalMedia(css.LayerWhen, forced, box, css.Decls("border-color: ButtonText")),
	}
}
