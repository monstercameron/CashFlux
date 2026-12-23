// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
)

var (
	inkBase = ds.Lazy{Build: func() css.Sheet {
		return css.Style(append(inkRules(), css.Decls("min-width: 0"))...)
	}}
	inkSteps = ds.Lazy{Build: func() css.Sheet {
		steps := ""
		for i, share := range []int{100, 72, 50, 34, 86, 60, 42, 26} {
			steps += "--fw-chart-" + strconv.Itoa(i+1) + ": color-mix(in srgb, var(--ink) " + strconv.Itoa(share) + "%, var(--fw-surface-elev)); "
		}
		return css.Style(css.Decls(steps + "min-width: 0"))
	}}
)

var inkOnly = ds.Lazy{Build: func() css.Sheet { return css.Style(inkRules()...) }}

// inked gives a drawing another ink than its own. Zero leaves it.
func inked(ink Ink) h.Item {
	if ink == 0 {
		return h.Group()
	}
	return h.Group(inkOnly.Sheet(), h.Data("ink", strconv.Itoa(int(ink))))
}

// InOneInk lets a chart of Widgets draw its parts in steps of one colour: the parts of what people
// own in OwnedInk, and those of what they owe in OwedInk.
func InOneInk(ctx context.Context, ink Ink, chart func(context.Context) h.Node) h.Node {
	return h.Div(inkBase.Sheet(), h.Data("ink", strconv.Itoa(int(ink))), h.Div(inkSteps.Sheet(), chart(ctx)))
}
