// SPDX-License-Identifier: MIT

package design

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// Notice shows a message in its place on the page, such as a warning or what went wrong. Pages use it
// and not widgets.Alert, which fades in. When the part around it is swapped, that can start before the
// message is in the page and then never ends, so that the message takes up its room and nobody sees it
// (monstercameron/GoWebFrameWerks#238). A message without its entrance is a small loss.
func Notice(ctx context.Context, o widgets.AlertOpts) h.Node {
	if o.Motion.Preset == kit.MotionDefault {
		o.Motion.Preset = kit.MotionNone
	}
	o.Attrs = append([]h.Item{h.Data("notice", "")}, o.Attrs...)
	o.Actions = WithSigns(ctx, o.Actions)
	return widgets.Alert(ctx, o)
}
