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
