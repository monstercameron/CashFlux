// SPDX-License-Identifier: MIT

package design

import (
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
)

// partKey marks a row with the part of the page's picture it belongs to.
const partKey = "part"

// pointing tells the picture of the page which row the pointer or the focus is on. The heading of a
// group belongs to no part, and leaving a row for it ends the pointing.
func (o RowsOpts) pointing() h.Item {
	if o.Pointed == nil {
		return h.Group()
	}
	at := func(e h.Event) { o.Pointed.Set(e.MatchedEl().Data(partKey)) }
	nowhere := func(h.Event) { o.Pointed.Set("") }
	return h.Group(
		h.Delegate("pointerover", "[data-row], [data-group]", at), h.OnPointerLeave(nowhere),
		h.Delegate("focusin", "[data-row], [data-group]", at), h.OnFocusOut(nowhere))
}

// pointedAt lets a row stand out while its part is pointed at, here or in the picture.
func (o RowsOpts) pointedAt(item rx.Read[Row]) h.Item {
	if o.Pointed == nil {
		return h.Group()
	}
	part := func(t *rx.Track) string { return item.Get(t).Part }
	return h.Group(h.BindAttr("data-"+partKey, part), h.BindAttr("data-pointed", func(t *rx.Track) string {
		return strconv.FormatBool(part(t) != "" && part(t) == o.Pointed.Get(t))
	}))
}
