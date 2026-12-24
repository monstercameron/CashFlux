// SPDX-License-Identifier: MIT

package design

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// TextLink is an action drawn as a quiet link, such as "All bills" at the end of a tile. Without an
// address it is a button that looks the same. For a link inside a sentence there is Link.
func TextLink(ctx context.Context, action widgets.Action) h.Node {
	return textLink(ctx, rx.Const(action))
}
