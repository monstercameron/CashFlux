// SPDX-License-Identifier: MIT

package design

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// LazyMenuForTest exposes lazyMenu to design_test so deferred menu construction is testable on native builds.
func LazyMenuForTest(ctx context.Context, o widgets.MenuOpts, buildItems func(context.Context) []widgets.MenuEntry) h.Node {
	return lazyMenu(ctx, o, buildItems, true)
}

// HoldMenuPaintForTest keeps back what a menu does after the browser has painted its button. paint lets it go
// on, and restore ends the hold.
func HoldMenuPaintForTest() (paint func() int, restore func()) {
	before, waiting := afterMenuPaint, []func(){}
	afterMenuPaint = func(_ context.Context, fn func()) { waiting = append(waiting, fn) }
	return func() int {
		n := len(waiting)
		for _, fn := range waiting {
			fn()
		}
		waiting = nil
		return n
	}, func() { afterMenuPaint = before }
}
