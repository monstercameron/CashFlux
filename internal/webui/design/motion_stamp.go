// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/graphics"
	"github.com/monstercameron/GoWebFrameWerks/web/storage"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

var stampStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("display: inline-flex; flex: none; width: fit-content; max-width: 100%; flex-direction: column; align-items: center; rotate: -4deg; padding: var(--fw-space-2xs) var(--fw-space-sm); border: 0.1875rem double var(--fw-emerald); border-radius: var(--fw-radius-sm); font-family: var(--fw-font-display); font-weight: var(--fw-weight-bold); line-height: 1.15; white-space: nowrap; color: var(--fw-emerald)"))
}}

// maxStamps is how many events the browser remembers.
const maxStamps = 200

// Stamp says in ink that something was achieved: a goal reached, a debt paid off, a month within its
// budgets. It stays on the record. The first time anybody sees it on this device it comes down
// before their eyes, once for each event; a sentence beside it says what was achieved. event is
// the id of the record with what happened to it, such as "goal-trip-reached".
func Stamp(ctx context.Context, event string, word kit.Text) h.Node {
	seen := storage.LocalSignal(ctx, "cashflux.stamps", []string(nil))
	v := visitOf(ctx)
	fresh := !slices.Contains(seen.Peek(), event)
	return h.Span(stampStyle.Sheet(), word.Node(ctx), h.OnMount(func(ctx context.Context, el *h.ElRef) {
		if !fresh || el.BoundingRect().Width == 0 {
			return
		}
		list := append(slices.Clone(seen.Peek()), event)
		seen.Set(list[max(len(list)-maxStamps, 0):])
		if !v.still(rx.Untracked()) {
			newMover(ctx, el).play(movement{wait: drawWait + drawTime, time: changeTime, ease: easeIn, frames: []graphics.Keyframe{
				{"scale": "1.9", "rotate": "-11deg", "opacity": "0"}, {"scale": "1.25", "rotate": "-6deg", "opacity": "0.5"}, {"scale": "0.96", "rotate": "-4deg", "opacity": "1"}, {"scale": "1", "rotate": "-4deg", "opacity": "1"},
			}}, nil)
		}
	}))
}
