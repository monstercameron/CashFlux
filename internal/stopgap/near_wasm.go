// SPDX-License-Identifier: MIT

//go:build js && wasm

package stopgap

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"
)

// NearWindow tells whether an element is in the window or at most margin away from it, such as
// "400px 0px". Call it in h.OnMount, when the element is on the page. It is false until the browser has
// looked.
//
// Replaced by observers.ObserveIntersection with the element itself:
// https://github.com/monstercameron/GoWebFrameWerks/issues/246
func NearWindow(ctx context.Context, el *h.ElRef, margin string) rx.Getter[bool] {
	element, ok := el.JS()
	if !ok {
		return rx.Const(false)
	}
	seen := observers.ObserveIntersection(ctx, element, observers.IntersectionOpts{RootMargin: margin})
	return func(t *rx.Track) bool { return seen(t).IsIntersecting }
}
